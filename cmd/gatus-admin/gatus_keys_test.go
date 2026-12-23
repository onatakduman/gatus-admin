package main

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// Gatus ignores keys it does not know, so a wrong key looks like a clean save.
// These tests pin the files to what Gatus v5.38.0 reads.

func section(t *testing.T, dir, file, key string) map[string]any {
	t.Helper()
	m, _ := readYAML(t, dir, file)[key].(map[string]any)
	return m
}

// save loads the page, applies edits to its main form and submits it.
func (b *browser) save(path, marker string, edits map[string]string) string {
	b.t.Helper()
	page := b.get(path)
	f := b.form(page, marker)
	for k, v := range edits {
		if !strings.Contains(page, `name="`+k+`"`) {
			b.t.Fatalf("%s has no field %q", path, k)
		}
		f.fields.Set(k, v)
	}
	code, body := b.submit(f)
	if code >= 500 {
		b.t.Fatalf("save %s = %d %s", path, code, body)
	}
	return body
}

// ── Security ─────────────────────────────────────────────────────────────────

func assertPassword(t *testing.T, basic map[string]any, password string) {
	t.Helper()
	enc, _ := basic["password-bcrypt-base64"].(string)
	hash, err := base64.URLEncoding.DecodeString(enc) // the alphabet Gatus uses
	if err != nil || enc == "" {
		t.Fatalf("password-bcrypt-base64 = %q: %v", enc, err)
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil {
		t.Errorf("the saved hash does not match the password: %v", err)
	}
	if len(basic) != 2 {
		t.Errorf("unexpected keys in %v", basic)
	}
}

func TestSecurityBasicIsSavedForGatus(t *testing.T) {
	b, dir := startPanel(t, false, nil)
	b.mustLogin()

	b.save("/admin/security", "auth_type", map[string]string{
		"auth_type": "basic", "basic_username": "alice", "basic_password": " s3cret$ "})
	sec := section(t, dir, "security.yaml", "security")
	if len(sec) != 1 || sec["basic"] == nil {
		t.Fatalf("security = %v, want only basic", sec)
	}
	basic := sec["basic"].(map[string]any)
	if basic["username"] != "alice" {
		t.Errorf("username = %v", basic["username"])
	}
	assertPassword(t, basic, " s3cret$ ")

	// Neither the password nor its hash goes back to the browser, and leaving
	// the field empty keeps the password.
	page := b.get("/admin/security")
	if strings.Contains(page, basic["password-bcrypt-base64"].(string)) {
		t.Error("the page exposes the password hash")
	}
	b.save("/admin/security", "auth_type", map[string]string{"basic_username": "bob"})
	after := section(t, dir, "security.yaml", "security")["basic"].(map[string]any)
	if after["username"] != "bob" || after["password-bcrypt-base64"] != basic["password-bcrypt-base64"] {
		t.Errorf("after renaming the user: %v", after)
	}

	b.save("/admin/security", "auth_type", map[string]string{"auth_type": "none"})
	if sec := section(t, dir, "security.yaml", "security"); sec != nil {
		t.Errorf("security still set: %v", sec)
	}
}

const oidcSecurity = `security:
  oidc:
    issuer-url: https://id.example.org
    redirect-url: https://status.example.org/authorization-code/callback
    client-id: gatus
    client-secret: secret
    scopes: [openid, email]
    allowed-subjects: [user-1, user-2]
    session-ttl: 1h
`

func TestSecurityOIDCIsSavedForGatus(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"security.yaml": oidcSecurity})
	b.mustLogin()
	b.save("/admin/security", "auth_type", nil)
	assertYAML(t, dir, "security.yaml", oidcSecurity)

	b.save("/admin/security", "auth_type", map[string]string{"oidc_allowed_subjects": "user-3"})
	assertYAML(t, dir, "security.yaml", strings.Replace(oidcSecurity, "user-1, user-2", "user-3", 1))
}

// Gatus does not start with an incomplete security section.
func TestSecurityRefusesWhatStopsGatus(t *testing.T) {
	for name, edits := range map[string]map[string]string{
		"no password":   {"auth_type": "basic", "basic_username": "alice"},
		"no username":   {"auth_type": "basic", "basic_password": "x"},
		"long password": {"auth_type": "basic", "basic_username": "alice", "basic_password": strings.Repeat("x", 73)},
		"empty OIDC":    {"auth_type": "oidc"},
		"wrong OIDC redirect": {"auth_type": "oidc", "oidc_issuer_url": "https://id.example.org", "oidc_client_id": "a",
			"oidc_client_secret": "b", "oidc_redirect_url": "https://status.example.org/callback"},
	} {
		t.Run(name, func(t *testing.T) {
			const before = "security: {}\n"
			b, dir := startPanel(t, false, map[string]string{"security.yaml": before})
			b.mustLogin()
			if body := b.save("/admin/security", "auth_type", edits); !strings.Contains(body, "not saved") {
				t.Error("the operator is not told that nothing was saved")
			}
			assertYAML(t, dir, "security.yaml", before)
		})
	}
}

func TestSecuritySavedByAnEarlierVersionIsConverted(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	for name, files := range map[string]map[string]string{
		"password":  {"security.yaml": "security: {authentication: {type: basic, basic: {username: alice, password: s3cret}}}"},
		"hash":      {"security.yaml": "security: {authentication: {type: basic, basic: {username: alice, password: '" + string(hash) + "'}}}"},
		"core page": {"core.yaml": "metrics: true\nsecurity: {basic: {username: alice, password: s3cret}}"},
	} {
		t.Run(name, func(t *testing.T) {
			b, dir := startPanel(t, false, files)
			b.mustLogin()
			if !strings.Contains(b.get("/admin/security"), "not applying") {
				t.Error("no warning that the status page is unprotected")
			}
			b.save("/admin/security", "auth_type", nil)
			basic, _ := section(t, dir, "security.yaml", "security")["basic"].(map[string]any)
			if basic["username"] != "alice" {
				t.Errorf("basic = %v", basic)
			}
			assertPassword(t, basic, "s3cret")
			if strings.Contains(b.get("/admin/security"), "not applying") {
				t.Error("the warning stays after saving")
			}
		})
	}
	t.Run("oidc", func(t *testing.T) {
		b, dir := startPanel(t, false, map[string]string{"security.yaml": `security:
  authentication:
    type: oidc
    oidc: {issuer-url: https://id.example.org, redirect-url: https://status.example.org/authorization-code/callback, client-id: a, client-secret: b}
  authorization: {default-role: viewer, admin-groups: [ops-team]}
`})
		b.mustLogin()
		if !strings.Contains(b.get("/admin/security"), "ops-team") {
			t.Error("the page does not show the groups that have no equivalent")
		}
		b.save("/admin/security", "auth_type", nil)
		assertYAML(t, dir, "security.yaml", `security: {oidc: {issuer-url: https://id.example.org, redirect-url: https://status.example.org/authorization-code/callback, client-id: a, client-secret: b, scopes: [openid]}}`)
	})
}

// Migrating a single config.yaml leaves security in core.yaml. Gatus refuses to
// merge two files that both set it, and losing it opens the status page.
func TestSecurityInCoreFile(t *testing.T) {
	const core = "metrics: true\nsecurity: {basic: {username: john, password-bcrypt-base64: aGFzaA==}}\n"
	b, dir := startPanel(t, false, map[string]string{"core.yaml": core})
	b.mustLogin()

	b.save("/admin/core", "web_port", nil)
	assertYAML(t, dir, "core.yaml", core)

	b.save("/admin/security", "auth_type", map[string]string{"basic_username": "jane"})
	assertYAML(t, dir, "core.yaml", "metrics: true\n")
	assertYAML(t, dir, "security.yaml", "security: {basic: {username: jane, password-bcrypt-base64: aGFzaA==}}")
}

// ── Maintenance ──────────────────────────────────────────────────────────────

func TestMaintenanceIsSavedForGatus(t *testing.T) {
	b, dir := startPanel(t, false, nil)
	b.mustLogin()

	f := b.form(b.get("/admin/maintenance"), `name="start"`)
	f.fields.Set("start", "23:00")
	f.fields.Set("duration", "1h30m")
	f.fields.Set("timezone", "Europe/Istanbul")
	f.fields["every"] = []string{"Monday", "Thursday"}
	b.submit(f)
	const want = `maintenance: {start: "23:00", duration: 1h30m, timezone: Europe/Istanbul, every: [Monday, Thursday]}`
	assertYAML(t, dir, "maintenance.yaml", want)

	b.save("/admin/maintenance", `name="start"`, nil)
	assertYAML(t, dir, "maintenance.yaml", want)

	f = b.form(b.get("/admin/maintenance"), `name="start"`)
	f.fields.Del("enabled")
	b.submit(f)
	if m := section(t, dir, "maintenance.yaml", "maintenance"); m["enabled"] != false || m["start"] != "23:00" {
		t.Errorf("after switching it off: %v", m)
	}
}

// `maintenance: {}` counts as enabled without a start, which stops Gatus.
func TestEmptyMaintenanceLeavesNoSection(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"maintenance.yaml": `maintenance: {start: "23:00", duration: 1h}`})
	b.mustLogin()
	b.save("/admin/maintenance", `name="start"`, map[string]string{"start": "", "duration": ""})
	if got := readYAML(t, dir, "maintenance.yaml"); len(got) != 0 {
		t.Errorf("got %v, want an empty file", got)
	}
}

func TestMaintenanceRefusesWhatStopsGatus(t *testing.T) {
	for name, edits := range map[string]map[string]string{
		"no duration":  {"start": "23:00", "duration": ""},
		"no start":     {"start": "", "duration": "1h"},
		"date":         {"start": "2026-04-20T22:00:00Z", "duration": "1h"},
		"over a day":   {"start": "23:00", "duration": "25h"},
		"bad duration": {"start": "23:00", "duration": "an hour"},
		"bad timezone": {"start": "23:00", "duration": "1h", "timezone": "Istanbul"},
		"bad day":      {"start": "23:00", "duration": "1h", "every": "monday"},
	} {
		t.Run(name, func(t *testing.T) {
			const before = `maintenance: {start: "01:00", duration: 2h}`
			b, dir := startPanel(t, false, map[string]string{"maintenance.yaml": before})
			b.mustLogin()
			body := b.save("/admin/maintenance", `name="start"`, edits)
			if !strings.Contains(body, "not saved") {
				t.Error("the operator is not told that nothing was saved")
			}
			assertYAML(t, dir, "maintenance.yaml", before)
		})
	}
}

func TestMaintenanceSavedByAnEarlierVersionIsConverted(t *testing.T) {
	for name, c := range map[string]struct{ old, want string }{
		"daily":      {`{windows: [{name: n, start: "2026-04-20T22:00:00Z", duration: 1h, recurring: daily}]}`, `{start: "22:00", duration: 1h, timezone: UTC}`},
		"weekly":     {`{windows: [{start: "2026-04-20T23:30:00-03:00", duration: 1h, recurring: weekly}]}`, `{start: "02:30", duration: 1h, timezone: UTC, every: [Tuesday]}`},
		"oldest":     {`{start: "23:00", end: "01:30", every: Monday}`, `{start: "23:00", duration: 2h30m, every: [Monday]}`},
		"second one": {`{windows: [{start: "2026-04-20T22:00:00Z", duration: 1h, recurring: none}, {start: "05:00", duration: 1h, recurring: daily}]}`, `{start: "05:00", duration: 1h}`},
	} {
		t.Run(name, func(t *testing.T) {
			b, dir := startPanel(t, false, map[string]string{"maintenance.yaml": "maintenance: " + c.old})
			b.mustLogin()
			if !strings.Contains(b.get("/admin/maintenance"), "earlier version") {
				t.Error("no notice about the conversion")
			}
			b.save("/admin/maintenance", `name="start"`, nil)
			assertYAML(t, dir, "maintenance.yaml", "maintenance: "+c.want)
		})
	}
	// A window that Gatus cannot express must not silence alerts more widely.
	t.Run("not expressible", func(t *testing.T) {
		b, dir := startPanel(t, false, map[string]string{"maintenance.yaml": `maintenance: {windows: [
  {name: move, start: "2026-04-20T22:00:00Z", duration: 1h, recurring: none},
  {name: backup, start: "2026-04-20T22:00:00Z", duration: 1h, recurring: daily, endpoints: [db]}]}`})
		b.mustLogin()
		page := b.get("/admin/maintenance")
		if !strings.Contains(page, "move") || !strings.Contains(page, "backup") {
			t.Error("the page does not name the windows it cannot carry over")
		}
		b.save("/admin/maintenance", `name="start"`, nil)
		if got := readYAML(t, dir, "maintenance.yaml"); len(got) != 0 {
			t.Errorf("got %v", got)
		}
	})
}

// ── Alerting ─────────────────────────────────────────────────────────────────

// gatusProviderKeys lists what each provider reads, taken from the Config and
// AlertProvider structs in Gatus v5.38.0. [] marks a list: Gatus does not start
// when it finds a plain string there.
var gatusProviderKeys = map[string]string{
	"aws-ses":         "access-key-id secret-access-key region from to",
	"clickup":         "api-url list-id token assignees[] status priority notify-all name content",
	"custom":          "url method body headers placeholders client",
	"datadog":         "api-key site tags[]",
	"discord":         "webhook-url title message-content",
	"email":           "from username password host port to client",
	"gitea":           "repository-url token assignees[] client",
	"github":          "repository-url token",
	"gitlab":          "webhook-url authorization-key severity monitoring-tool environment-name service",
	"googlechat":      "webhook-url client",
	"gotify":          "server-url token priority title",
	"homeassistant":   "url token",
	"ifttt":           "webhook-key event-name",
	"ilert":           "integration-key",
	"incident-io":     "url auth-token source-url metadata",
	"line":            "channel-access-token user-ids[]",
	"matrix":          "server-url access-token internal-room-id",
	"mattermost":      "webhook-url channel client",
	"messagebird":     "access-key originator recipients",
	"n8n":             "webhook-url title",
	"newrelic":        "insert-key account-id region",
	"ntfy":            "topic url priority token email click disable-firebase disable-cache",
	"opsgenie":        "api-key priority source entity-prefix alias-prefix tags[]",
	"pagerduty":       "integration-key",
	"plivo":           "auth-id auth-token from to[]",
	"pushover":        "application-token user-key title priority resolved-priority sound ttl device",
	"rocketchat":      "webhook-url channel",
	"sendgrid":        "api-key from to client",
	"signal":          "api-url number recipients[]",
	"signl4":          "team-secret",
	"slack":           "webhook-url title",
	"splunk":          "hec-url hec-token source sourcetype index",
	"squadcast":       "webhook-url",
	"teams-workflows": "webhook-url title",
	"telegram":        "token id topic-id api-url client",
	"twilio":          "sid token from to text-twilio-triggered text-twilio-resolved",
	"vonage":          "api-key api-secret from to[]",
	"webex":           "webhook-url",
	"zapier":          "webhook-url",
	"zulip":           "bot-email bot-api-key domain channel-id topic",
}

func TestEveryProviderFieldReachesGatus(t *testing.T) {
	b, dir := startPanel(t, false, nil)
	b.mustLogin()
	page := b.get("/admin/alerting")
	f := b.form(page, "ntfy_enabled")
	filled := 0
	for k := range f.fields {
		if f.fields.Get(k) == "" {
			f.fields.Set(k, "1")
			filled++
		}
	}
	for _, m := range strings.Split(page, `name="`)[1:] {
		if name, _, _ := strings.Cut(m, `"`); strings.HasSuffix(name, "_enabled") {
			f.fields.Set(name, "on")
		}
	}
	b.submit(f)

	saved, values := section(t, dir, "alerting.yaml", "alerting"), 0
	for provider, keys := range gatusProviderKeys {
		cfg, _ := saved[provider].(map[string]any)
		if cfg == nil {
			t.Errorf("%s was not saved", provider)
			continue
		}
		known := map[string]bool{"default-alert": true}
		for _, k := range strings.Fields(keys) {
			name, isList := strings.CutSuffix(k, "[]")
			known[name] = true
			if _, got := cfg[name].([]any); cfg[name] != nil && got != isList {
				t.Errorf("%s.%s = %#v, list wanted: %v", provider, name, cfg[name], isList)
			}
		}
		for k := range cfg {
			if !known[k] {
				t.Errorf("Gatus does not read %s.%s", provider, k)
			}
			values++
		}
	}
	for provider := range saved {
		if gatusProviderKeys[provider] == "" {
			t.Errorf("Gatus has no provider %q", provider)
		}
	}
	if values < 100 || filled < 100 {
		t.Errorf("only %d fields filled and %d values saved", filled, values)
	}
}

func TestAlertingSavedByAnEarlierVersionIsConverted(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"alerting.yaml": `alerting:
  ntfy: {server-url: https://ntfy.example.org, topic: ops}
  awsses: {region: eu-central-1, from: a@example.org, to: b@example.org}
  twilio: {account-sid: AC1, auth-token: tok, from: "+1", to: "+2"}
  matrix: {homeserver-url: https://m.example.org, user-id: "@a:m", password: pw, room-id: "!r:m"}
  line: {token: tok, user-id: U1}
  zulip: {api-url: https://org.zulipchat.com/api/v1, api-key: key, bot-name: bot@example.org, to: alerts}
  newrelic: {api-key: key, account-id: "1"}
  ilert: {api-key: key, incident-key: inc}
  incident-io: {routing-key: rk}
  signal: {url: https://signal.example.org, number: "+1", recipients: ["+2"]}
  splunk: {hec-url: https://s.example.org, hec-token: tok, source-type: gatus}
  vonage: {api-key: a, api-secret: b, from: c, to: "+1, +2"}
  plivo: {auth-id: a, auth-token: b, from: c, to: "+1"}
  slack: {webhook-url: https://s.example.org, channel: ops}
`})
	b.mustLogin()
	if page := b.get("/admin/alerting"); !strings.Contains(page, "ntfy.server-url") || !strings.Contains(page, "https://ntfy.example.org") {
		t.Error("the page does not show and explain the old ntfy address")
	}
	b.save("/admin/alerting", "ntfy_enabled", nil)
	// Values without an equivalent (Matrix password, incident.io routing key,
	// Slack channel) stay in the file; Gatus skips them.
	assertYAML(t, dir, "alerting.yaml", `alerting:
  ntfy: {url: https://ntfy.example.org, topic: ops}
  aws-ses: {region: eu-central-1, from: a@example.org, to: b@example.org}
  twilio: {sid: AC1, token: tok, from: "+1", to: "+2"}
  matrix: {server-url: https://m.example.org, access-token: "", internal-room-id: "!r:m", user-id: "@a:m", password: pw}
  line: {channel-access-token: tok, user-ids: [U1]}
  zulip: {domain: org.zulipchat.com, bot-api-key: key, bot-email: bot@example.org, channel-id: "", topic: alerts}
  newrelic: {insert-key: key, account-id: "1"}
  ilert: {integration-key: key, incident-key: inc}
  incident-io: {url: "", auth-token: "", routing-key: rk}
  signal: {api-url: https://signal.example.org, number: "+1", recipients: ["+2"]}
  splunk: {hec-url: https://s.example.org, hec-token: tok, sourcetype: gatus}
  vonage: {api-key: a, api-secret: b, from: c, to: ["+1", "+2"]}
  plivo: {auth-id: a, auth-token: b, from: c, to: ["+1"]}
  slack: {webhook-url: https://s.example.org, channel: ops}
`)
	if strings.Contains(b.get("/admin/alerting"), "ntfy.server-url") {
		t.Error("the notice stays after saving")
	}
}

// Gatus has been using the right key, so that value wins; the other one stays.
func TestAlertingKeepsTheKeyGatusAlreadyReads(t *testing.T) {
	const doc = `alerting: {ntfy: {url: https://live.example.org, server-url: https://old.example.org, topic: x}, aws-ses: {from: a@b, to: c@d}, awsses: {from: x@y, to: z@w}}`
	b, dir := startPanel(t, false, map[string]string{"alerting.yaml": doc})
	b.mustLogin()
	b.save("/admin/alerting", "ntfy_enabled", nil)
	assertYAML(t, dir, "alerting.yaml", doc)
}

const fullAlerting = `x-shared: &shared {insecure: true}
alerting:
  telegram:
    token: tok
    id: "-100"
    topic-id: "7"
    client: *shared
    overrides:
      - {group: core, id: "-200"}
    default-alert: {description: down, failure-threshold: 5, provider-override: {id: "-300"}, minimum-reminder-interval: 6h}
  custom:
    url: https://hook.example.org
    headers: {Authorization: Bearer x}
    placeholders: {ALERT_TRIGGERED_OR_RESOLVED: {TRIGGERED: down, RESOLVED: up}}
    body: |
      {"text":
       "[ENDPOINT_NAME]"}
  plivo:
    auth-id: a
    auth-token: b
    from: "+1"
    to: ["+15550001", "+15550002"]
    overrides:
      - {group: core, from: +15550003}
  ntfy:
    topic: ops
    default-alert: {enabled: false, send-on-resolved: false}
`

func TestAlertingSaveKeepsWhatTheFormDoesNotShow(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"alerting.yaml": fullAlerting})
	b.mustLogin()

	f := b.form(b.get("/admin/alerting"), "ntfy_enabled")
	// A browser sends line breaks in a textarea as CRLF.
	f.fields.Set("custom_body", strings.ReplaceAll(f.fields.Get("custom_body"), "\n", "\r\n"))
	if _, body := b.submit(f); strings.Contains(body, "not saved") {
		t.Error("saving without a change warns about providers nobody touched")
	}
	assertYAML(t, dir, "alerting.yaml", fullAlerting)

	// The unquoted phone number keeps its plus sign.
	raw := fmt.Sprint(b.get("/admin/advanced/alerting.yaml"))
	if !strings.Contains(raw, "15550003") || !strings.Contains(raw, "+15550003") && !strings.Contains(raw, "&#43;15550003") {
		t.Errorf("the number in overrides changed:\n%s", raw)
	}
}

func TestAlertingSaveDoesNotWarnAboutUntouchedProviders(t *testing.T) {
	b, _ := startPanel(t, false, nil)
	b.mustLogin()
	if body := b.save("/admin/alerting", "ntfy_enabled", nil); strings.Contains(body, "not saved") {
		t.Error("an untouched form is reported as not saved")
	}
}

func TestDefaultAlertFollowsTheForm(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"alerting.yaml": fullAlerting})
	b.mustLogin()
	b.save("/admin/alerting", "ntfy_enabled", map[string]string{
		"telegram_failure_threshold": "9", "telegram_send_on_resolved": "on", "custom_success_threshold": "4"})
	got := section(t, dir, "alerting.yaml", "alerting")
	want := parseYAML(t, `{description: down, failure-threshold: 9, send-on-resolved: true, provider-override: {id: "-300"}, minimum-reminder-interval: 6h}`)
	if da := got["telegram"].(map[string]any)["default-alert"]; !reflect.DeepEqual(da, want) {
		t.Errorf("telegram default-alert = %v, want %v", da, want)
	}
	if da, _ := got["custom"].(map[string]any)["default-alert"].(map[string]any); da["success-threshold"] != 4 {
		t.Errorf("custom default-alert = %v", da)
	}
}

// ── External endpoints and suites ────────────────────────────────────────────

func (b *browser) deleteRow(path, group, name string) {
	b.t.Helper()
	for _, r := range rowRe.FindAllString(b.get(path), -1) {
		if strings.Contains(r, "<strong>"+name+"</strong>") && strings.Contains(r, ">"+group+"</span>") {
			if code, body := b.submit(b.form(r, "delete")); code != 200 {
				b.t.Fatalf("delete = %d %s", code, body)
			}
			return
		}
	}
	b.t.Fatalf("no row for %s/%s", group, name)
}

func TestExternalEndpointsAreIdentifiedByGroupAndName(t *testing.T) {
	const alpha = `{name: job, group: alpha, token: a, maintenance-windows: [{start: "01:00", duration: 1h}]}`
	b, dir := startPanel(t, false, map[string]string{"external-endpoints.yaml": "external-endpoints: [" + alpha + ", {name: job, group: beta, token: b}]"})
	b.mustLogin()

	b.deleteRow("/admin/external-endpoints", "beta", "job")
	assertYAML(t, dir, "external-endpoints.yaml", "external-endpoints: ["+alpha+"]")

	b.save("/admin/external-endpoints", "heartbeat_interval", map[string]string{"name": "job", "group": "beta", "token": "c"})
	want := "external-endpoints: [" + alpha + ", {name: job, group: beta, token: c}]"
	assertYAML(t, dir, "external-endpoints.yaml", want)

	// Same key for Gatus, which would then refuse to start.
	b.save("/admin/external-endpoints", "heartbeat_interval", map[string]string{"name": "JOB", "group": "beta", "token": "d"})
	assertYAML(t, dir, "external-endpoints.yaml", want)
}

func TestSuitesAreDeletedByGroupAndName(t *testing.T) {
	const alpha = `{name: flow, group: alpha, endpoints: [{name: a, url: "https://a.example.org"}]}`
	b, dir := startPanel(t, false, map[string]string{"suites.yaml": "suites: [" + alpha + `, {name: flow, group: beta, endpoints: [{name: b, url: "https://b.example.org"}]}]`})
	b.mustLogin()
	b.deleteRow("/admin/suites", "beta", "flow")
	assertYAML(t, dir, "suites.yaml", "suites: ["+alpha+"]")

	// Unlike endpoints, Gatus wants suite names to be unique across groups.
	b.save("/admin/suites", "context", map[string]string{"name": "flow", "group": "gamma"})
	assertYAML(t, dir, "suites.yaml", "suites: ["+alpha+"]")
}

func TestDeletingSomethingUnknownChangesNothing(t *testing.T) {
	const doc = "external-endpoints: [{name: job, group: alpha, token: a}]"
	b, dir := startPanel(t, false, map[string]string{"external-endpoints.yaml": doc})
	b.mustLogin()
	f := b.form(b.get("/admin/external-endpoints"), "delete")
	f.fields = url.Values{"gorilla.csrf.Token": f.fields["gorilla.csrf.Token"], "group": {"other"}, "name": {"job"}}
	if code, _ := b.submit(f); code != 404 {
		t.Errorf("delete = %d, want 404", code)
	}
	assertYAML(t, dir, "external-endpoints.yaml", doc)
}
