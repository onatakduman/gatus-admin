package handlers

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

func (h *Handlers) loadEndpoints() (*configio.EndpointsFileDoc, error) {
	doc := &configio.EndpointsFileDoc{}
	if err := configio.Load(h.path(configio.EndpointsFile), doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (h *Handlers) saveEndpoints(doc *configio.EndpointsFileDoc) error {
	return configio.Save(h.path(configio.EndpointsFile), doc)
}

func (h *Handlers) EndpointsList(w http.ResponseWriter, r *http.Request) {
	doc, err := h.loadEndpoints()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	groups := map[string]bool{}
	for _, e := range doc.Endpoints {
		if e.Group != "" {
			groups[e.Group] = true
		}
	}
	groupList := make([]string, 0, len(groups))
	for g := range groups {
		groupList = append(groupList, g)
	}
	sort.Strings(groupList)
	h.render(w, r, "endpoints.html", map[string]any{
		"Endpoints": doc.Endpoints,
		"Groups":    groupList,
		"AlertRows": buildAlertRows(nil, 2),
		"Problems":  h.problems(),
	})
}

// checkKey fails when Gatus already uses the key of group and name for something
// else. It would not start with both.
func (h *Handlers) checkKey(group, name string) error {
	keys, err := configio.LoadKeys(h.ConfigDir)
	if err != nil {
		return err
	}
	return keyTaken(keys, group, name)
}

func keyTaken(keys configio.Keys, group, name string) error {
	if other, ok := keys.Find(group, name); ok {
		return fmt.Errorf("%s has the same key in Gatus as %s, which already exists", endpointLabel(group, name), other)
	}
	return nil
}

func parseSharedEndpointFields(r *http.Request) configio.Endpoint {
	e := configio.Endpoint{
		Group:    strings.TrimSpace(r.FormValue("group")),
		Method:   strings.TrimSpace(r.FormValue("method")),
		Body:     r.FormValue("body"),
		Interval: strings.TrimSpace(r.FormValue("interval")),
	}
	if r.FormValue("graphql") == "on" {
		t := true
		e.GraphQL = &t
	}
	for _, c := range strings.Split(r.FormValue("conditions"), "\n") {
		c = strings.TrimSpace(c)
		if c != "" {
			e.Conditions = append(e.Conditions, c)
		}
	}
	headers := map[string]string{}
	for _, line := range strings.Split(r.FormValue("headers"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			headers[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	if len(headers) > 0 {
		e.Headers = headers
	}
	labels := map[string]string{}
	for _, line := range strings.Split(r.FormValue("extra_labels"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			labels[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	if len(labels) > 0 {
		e.ExtraLabels = labels
	}
	e.Alerts = parseAlerts(r, nil)

	// Client options
	timeout := strings.TrimSpace(r.FormValue("client_timeout"))
	proxy := strings.TrimSpace(r.FormValue("client_proxy_url"))
	resolver := strings.TrimSpace(r.FormValue("client_dns_resolver"))
	tunnel := strings.TrimSpace(r.FormValue("client_tunnel"))
	insecure := r.FormValue("client_insecure") == "on"
	ignoreRedirect := r.FormValue("client_ignore_redirect") == "on"
	if timeout != "" || proxy != "" || resolver != "" || tunnel != "" || insecure || ignoreRedirect {
		co := &configio.ClientOpts{Timeout: timeout, ProxyURL: proxy, DNSResolver: resolver, Tunnel: tunnel}
		if insecure {
			co.Insecure = &insecure
		}
		if ignoreRedirect {
			co.IgnoreRedirect = &ignoreRedirect
		}
		e.Client = co
	}

	// DNS
	dnsType := strings.TrimSpace(r.FormValue("dns_query_type"))
	dnsName := strings.TrimSpace(r.FormValue("dns_query_name"))
	if dnsType != "" || dnsName != "" {
		e.DNS = &configio.EndpointDNS{QueryType: dnsType, QueryName: dnsName}
	}

	// SSH
	sshUser := strings.TrimSpace(r.FormValue("ssh_username"))
	sshPass := strings.TrimSpace(r.FormValue("ssh_password"))
	if sshUser != "" || sshPass != "" {
		e.SSH = &configio.EndpointSSH{Username: sshUser, Password: sshPass}
	}

	// Endpoint UI hide-*
	hideHost := r.FormValue("ui_hide_hostname") == "on"
	hideURL := r.FormValue("ui_hide_url") == "on"
	hideErr := r.FormValue("ui_hide_errors") == "on"
	if hideHost || hideURL || hideErr {
		e.UI = &configio.EndpointUI{HideHostname: hideHost, HideURL: hideURL, HideErrors: hideErr}
	}

	return e
}

// alertTypes is the set of alert providers Gatus accepts on an endpoint. Kept
// here rather than in the template so an endpoint carrying a type this build
// does not know about still round-trips instead of being silently reset.
var alertTypes = []string{
	"aws-ses", "clickup", "custom", "datadog", "discord", "email", "gitea",
	"github", "gitlab", "googlechat", "gotify", "homeassistant", "ifttt",
	"ilert", "incident-io", "line", "matrix", "mattermost", "messagebird",
	"n8n", "newrelic", "ntfy", "opsgenie", "pagerduty", "plivo", "pushover",
	"rocketchat", "sendgrid", "signal", "signl4", "slack", "splunk",
	"squadcast", "teams", "teams-workflows", "telegram", "twilio", "vonage",
	"webex", "zapier", "zulip",
}

// maxAlertRows caps how far parseAlerts walks the indexed form fields. The form
// renders far fewer; the cap only stops a hand-crafted request from looping.
const maxAlertRows = 64

// alertRow is one editable alert in the endpoint form. Types carries the option
// list for that row, including the row's own type when it is not one we ship.
type alertRow struct {
	Index int
	Alert configio.Alert
	Types []string
}

// buildAlertRows renders the endpoint's alerts followed by blank rows, so an
// operator can add alerts without the form needing JavaScript.
func buildAlertRows(alerts []configio.Alert, blanks int) []alertRow {
	rows := make([]alertRow, 0, len(alerts)+blanks)
	for i, a := range alerts {
		rows = append(rows, alertRow{Index: i, Alert: a, Types: typesFor(a.Type)})
	}
	for i := 0; i < blanks; i++ {
		rows = append(rows, alertRow{Index: len(alerts) + i, Types: alertTypes})
	}
	return rows
}

// endpointMethods are the HTTP methods the edit form offers.
var endpointMethods = []string{"GET", "POST", "PUT", "DELETE", "HEAD"}

// methodsFor adds the endpoint's own method when it is not one we offer, so
// that saving does not reset it to the default.
func methodsFor(current string) []string {
	if current == "" || slices.Contains(endpointMethods, current) {
		return endpointMethods
	}
	return append([]string{current}, endpointMethods...)
}

func typesFor(current string) []string {
	if current == "" {
		return alertTypes
	}
	for _, t := range alertTypes {
		if t == current {
			return alertTypes
		}
	}
	out := make([]string, 0, len(alertTypes)+1)
	out = append(out, current)
	return append(out, alertTypes...)
}

// parseAlerts reads the indexed alert rows (alert_0_type, alert_0_description,
// …). Rows are indexed rather than posted as parallel arrays because unchecked
// checkboxes are not submitted at all, which would shift every later row.
//
// old holds the alerts the rows were rendered from. A row that still has the
// same type keeps what the form cannot express: keys without a field, and an
// explicit true/false, which differs from a missing key once the provider
// defines a default-alert.
func parseAlerts(r *http.Request, old []configio.Alert) []configio.Alert {
	var alerts []configio.Alert
	for i := 0; i < maxAlertRows; i++ {
		prefix := fmt.Sprintf("alert_%d_", i)
		alertType := strings.TrimSpace(r.FormValue(prefix + "type"))
		if alertType == "" {
			continue
		}
		var prev configio.Alert
		if i < len(old) && old[i].Type == alertType {
			prev = old[i]
		}
		a := configio.Alert{
			Extra:                   prev.Extra,
			Type:                    alertType,
			Description:             strings.TrimSpace(r.FormValue(prefix + "description")),
			MinimumReminderInterval: strings.TrimSpace(r.FormValue(prefix + "minimum_reminder_interval")),
		}
		if v, err := strconv.Atoi(strings.TrimSpace(r.FormValue(prefix + "failure_threshold"))); err == nil {
			a.FailureThreshold = v
		}
		if v, err := strconv.Atoi(strings.TrimSpace(r.FormValue(prefix + "success_threshold"))); err == nil {
			a.SuccessThreshold = v
		}
		if on := r.FormValue(prefix+"send_on_resolved") == "on"; on || prev.SendOnResolved != nil {
			a.SendOnResolved = &on
		}
		// Gatus treats a missing `enabled` as true, so only an explicit opt-out
		// needs writing — that keeps the YAML free of redundant `enabled: true`.
		if on := r.FormValue(prefix+"enabled") == "on"; !on || prev.Enabled != nil {
			a.Enabled = &on
		}
		alerts = append(alerts, a)
	}
	return alerts
}

func parseEndpointForm(r *http.Request) (configio.Endpoint, error) {
	if err := r.ParseForm(); err != nil {
		return configio.Endpoint{}, err
	}
	e := parseSharedEndpointFields(r)
	e.Name = strings.TrimSpace(r.FormValue("name"))
	e.URL = strings.TrimSpace(r.FormValue("url"))
	return e, nil
}

// applyEditForm returns old with the fields the edit form shows replaced by what
// was posted. Everything else on the endpoint is left alone.
func applyEditForm(r *http.Request, old configio.Endpoint) (configio.Endpoint, error) {
	posted, err := parseEndpointForm(r)
	if err != nil {
		return old, err
	}
	e := old
	e.Name = posted.Name
	e.Group = posted.Group
	e.URL = posted.URL
	e.Method = posted.Method
	e.Body = posted.Body
	e.Interval = posted.Interval
	e.Conditions = posted.Conditions
	e.Headers = posted.Headers
	e.Alerts = parseAlerts(r, old.Alerts)
	return e, nil
}

// findEndpoint returns the index of the endpoint with this exact group and
// name, or -1. The name alone is not enough: Gatus allows it once per group.
func findEndpoint(endpoints []configio.Endpoint, group, name string) int {
	for i, e := range endpoints {
		if e.Group == group && e.Name == name {
			return i
		}
	}
	return -1
}

func endpointLabel(group, name string) string {
	if group == "" {
		return name
	}
	return group + "/" + name
}

func editURL(group, name string) string {
	return "/admin/endpoints/edit?" + url.Values{"group": {group}, "name": {name}}.Encode()
}

func deriveNameFromURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		return u.Hostname()
	}
	return rawURL
}

func (h *Handlers) EndpointCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	shared := parseSharedEndpointFields(r)
	urls := r.Form["url"]
	names := r.Form["name"]

	doc, err := h.loadEndpoints()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	keys, err := configio.LoadKeys(h.ConfigDir)
	if err != nil {
		h.flashErr(r, w, "no endpoints added ("+err.Error()+")")
		http.Redirect(w, r, "/admin/endpoints", http.StatusFound)
		return
	}

	added, skipped, empty := 0, 0, 0
	var firstErr string
	for i, rawURL := range urls {
		u := strings.TrimSpace(rawURL)
		if u == "" {
			empty++
			continue
		}
		var name string
		if i < len(names) {
			name = strings.TrimSpace(names[i])
		}
		if name == "" {
			name = deriveNameFromURL(u)
		}
		if name == "" {
			if firstErr == "" {
				firstErr = "could not derive name for URL: " + u
			}
			skipped++
			continue
		}
		if err := keyTaken(keys, shared.Group, name); err != nil {
			skipped++
			if firstErr == "" {
				firstErr = err.Error()
			}
			continue
		}
		ep := shared
		ep.Name = name
		ep.URL = u
		doc.Endpoints = append(doc.Endpoints, ep)
		keys = append(keys, configio.Keyed{Kind: configio.KindEndpoint, Group: ep.Group, Name: ep.Name})
		added++
	}

	if added == 0 {
		h.flashErr(r, w, "no endpoints added"+ifStr(firstErr != "", " ("+firstErr+")"))
		http.Redirect(w, r, "/admin/endpoints", http.StatusFound)
		return
	}
	if err := h.saveEndpoints(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	msg := "added " + itoa(added)
	if skipped > 0 {
		msg += ", skipped " + itoa(skipped)
	}
	if firstErr != "" {
		msg += " (" + firstErr + ")"
	}
	h.flashOk(r, w, msg)
	http.Redirect(w, r, "/admin/endpoints", http.StatusFound)
}

func ifStr(cond bool, s string) string {
	if cond {
		return s
	}
	return ""
}

func (h *Handlers) EndpointEdit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	doc, err := h.loadEndpoints()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	idx := findEndpoint(doc.Endpoints, q.Get("group"), q.Get("name"))
	if idx == -1 {
		http.NotFound(w, r)
		return
	}
	found := &doc.Endpoints[idx]
	headerLines := []string{}
	for k, v := range found.Headers {
		headerLines = append(headerLines, k+": "+v)
	}
	h.render(w, r, "endpoint_edit.html", map[string]any{
		"Endpoint":         found,
		"Methods":          methodsFor(found.Method),
		"AlertRows":        buildAlertRows(found.Alerts, 2),
		"ConditionsJoined": strings.Join(found.Conditions, "\n"),
		"HeadersJoined":    strings.Join(headerLines, "\n"),
	})
}

func (h *Handlers) EndpointUpdate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	group, name := r.PostFormValue("original_group"), r.PostFormValue("original_name")
	doc, err := h.loadEndpoints()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	idx := findEndpoint(doc.Endpoints, group, name)
	if idx == -1 {
		http.NotFound(w, r)
		return
	}
	updated, err := applyEditForm(r, doc.Endpoints[idx])
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	keys, err := configio.LoadKeys(h.ConfigDir)
	if err == nil {
		err = keyTaken(keys.WithoutEndpoint(group, name), updated.Group, updated.Name)
	}
	if err != nil {
		h.flashErr(r, w, "not saved: "+err.Error())
		http.Redirect(w, r, editURL(group, name), http.StatusFound)
		return
	}
	doc.Endpoints[idx] = updated
	if err := h.saveEndpoints(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "endpoint updated: "+endpointLabel(updated.Group, updated.Name))
	http.Redirect(w, r, "/admin/endpoints", http.StatusFound)
}

func (h *Handlers) EndpointDelete(w http.ResponseWriter, r *http.Request) {
	group, name := r.PostFormValue("group"), r.PostFormValue("name")
	doc, err := h.loadEndpoints()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	idx := findEndpoint(doc.Endpoints, group, name)
	if idx == -1 {
		http.NotFound(w, r)
		return
	}
	doc.Endpoints = append(doc.Endpoints[:idx], doc.Endpoints[idx+1:]...)
	if err := h.saveEndpoints(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "endpoint deleted: "+endpointLabel(group, name))
	http.Redirect(w, r, "/admin/endpoints", http.StatusFound)
}

func (h *Handlers) EndpointsBulkGet(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, "endpoints_bulk.html", nil)
}

func (h *Handlers) EndpointsBulkPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	content := r.FormValue("yaml")
	content = strings.TrimSpace(content)
	if content == "" {
		h.flashErr(r, w, "empty input")
		http.Redirect(w, r, "/admin/endpoints/bulk", http.StatusFound)
		return
	}

	var parsed []configio.Endpoint
	if err := yaml.Unmarshal([]byte(content), &parsed); err != nil {
		var wrap struct {
			Endpoints []configio.Endpoint `yaml:"endpoints"`
		}
		if err2 := yaml.Unmarshal([]byte(content), &wrap); err2 != nil {
			h.flashErr(r, w, "parse error: "+err.Error())
			http.Redirect(w, r, "/admin/endpoints/bulk", http.StatusFound)
			return
		}
		parsed = wrap.Endpoints
	}
	if len(parsed) == 0 {
		h.flashErr(r, w, "no endpoints parsed")
		http.Redirect(w, r, "/admin/endpoints/bulk", http.StatusFound)
		return
	}

	doc, err := h.loadEndpoints()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	keys, err := configio.LoadKeys(h.ConfigDir)
	if err != nil {
		h.flashErr(r, w, "nothing imported: "+err.Error())
		http.Redirect(w, r, "/admin/endpoints/bulk", http.StatusFound)
		return
	}
	added, skipped := 0, 0
	var firstErr string
	for _, e := range parsed {
		if e.Name == "" || e.URL == "" {
			skipped++
			if firstErr == "" {
				firstErr = "an endpoint needs a name and a url"
			}
			continue
		}
		if err := keyTaken(keys, e.Group, e.Name); err != nil {
			skipped++
			if firstErr == "" {
				firstErr = err.Error()
			}
			continue
		}
		doc.Endpoints = append(doc.Endpoints, e)
		keys = append(keys, configio.Keyed{Kind: configio.KindEndpoint, Group: e.Group, Name: e.Name})
		added++
	}
	if err := h.saveEndpoints(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "imported "+itoa(added)+", skipped "+itoa(skipped)+ifStr(firstErr != "", " ("+firstErr+")"))
	http.Redirect(w, r, "/admin/endpoints", http.StatusFound)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 8)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	if neg {
		buf = append([]byte{'-'}, buf...)
	}
	return string(buf)
}
