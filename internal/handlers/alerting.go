package handlers

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

func (h *Handlers) AlertingGet(w http.ResponseWriter, r *http.Request) {
	doc, moved, err := configio.LoadAlerting(h.path(configio.AlertingFile))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, r, "alerting.html", map[string]any{"Alerting": doc.Alerting, "Moved": moved})
}

func (h *Handlers) AlertingPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	doc, _, err := configio.LoadAlerting(h.path(configio.AlertingFile))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// The form decides which of the providers it shows stay, and only sets the
	// fields it shows on them. Everything else carries over from the file.
	old := doc.Alerting
	doc.Alerting = configio.FullAlertingSettings{Extra: old.Extra}

	s := &doc.Alerting

	if enabled(r, "ntfy") {
		priority, _ := strconv.Atoi(formStr(r, "ntfy_priority"))
		p := keep(old.Ntfy)
		p.URL = formStr(r, "ntfy_server_url")
		p.Topic = formStr(r, "ntfy_topic")
		p.Token = formStr(r, "ntfy_token")
		p.Priority = priority
		p.Click = formStr(r, "ntfy_click")
		p.DefaultAlert = defaultAlertFrom(r, "ntfy", p.DefaultAlert)
		s.Ntfy = p
	}
	if enabled(r, "slack") {
		p := keep(old.Slack)
		p.WebhookURL = formStr(r, "slack_webhook_url")
		p.Title = formStr(r, "slack_title")
		p.DefaultAlert = defaultAlertFrom(r, "slack", p.DefaultAlert)
		s.Slack = p
	}
	if enabled(r, "discord") {
		p := keep(old.Discord)
		p.WebhookURL = formStr(r, "discord_webhook_url")
		p.Title = formStr(r, "discord_title")
		p.MessageContent = formStr(r, "discord_message")
		p.DefaultAlert = defaultAlertFrom(r, "discord", p.DefaultAlert)
		s.Discord = p
	}
	if enabled(r, "telegram") {
		p := keep(old.Telegram)
		p.Token = formStr(r, "telegram_token")
		p.ID = formStr(r, "telegram_id")
		p.DefaultAlert = defaultAlertFrom(r, "telegram", p.DefaultAlert)
		s.Telegram = p
	}
	if enabled(r, "email") {
		port, _ := strconv.Atoi(formStr(r, "email_port"))
		p := keep(old.Email)
		p.From = formStr(r, "email_from")
		p.Username = formStr(r, "email_username")
		p.Password = formStr(r, "email_password")
		p.Host = formStr(r, "email_host")
		p.Port = port
		p.To = formStr(r, "email_to")
		p.DefaultAlert = defaultAlertFrom(r, "email", p.DefaultAlert)
		s.Email = p
	}
	if enabled(r, "pagerduty") {
		p := keep(old.PagerDuty)
		p.IntegrationKey = formStr(r, "pagerduty_integration_key")
		p.DefaultAlert = defaultAlertFrom(r, "pagerduty", p.DefaultAlert)
		s.PagerDuty = p
	}
	if enabled(r, "opsgenie") {
		p := keep(old.Opsgenie)
		p.APIKey = formStr(r, "opsgenie_api_key")
		p.Priority = formStr(r, "opsgenie_priority")
		p.Tags = splitCSV(formStr(r, "opsgenie_tags"))
		p.DefaultAlert = defaultAlertFrom(r, "opsgenie", p.DefaultAlert)
		s.Opsgenie = p
	}
	if enabled(r, "pushover") {
		priority, _ := strconv.Atoi(formStr(r, "pushover_priority"))
		p := keep(old.Pushover)
		p.ApplicationToken = formStr(r, "pushover_app_token")
		p.UserKey = formStr(r, "pushover_user_key")
		p.Priority = priority
		p.DefaultAlert = defaultAlertFrom(r, "pushover", p.DefaultAlert)
		s.Pushover = p
	}
	if enabled(r, "gotify") {
		priority, _ := strconv.Atoi(formStr(r, "gotify_priority"))
		p := keep(old.Gotify)
		p.ServerURL = formStr(r, "gotify_server_url")
		p.Token = formStr(r, "gotify_token")
		p.Priority = priority
		p.Title = formStr(r, "gotify_title")
		p.DefaultAlert = defaultAlertFrom(r, "gotify", p.DefaultAlert)
		s.Gotify = p
	}
	if enabled(r, "github") {
		p := keep(old.GitHub)
		p.RepositoryURL = formStr(r, "github_repository_url")
		p.Token = formStr(r, "github_token")
		p.DefaultAlert = defaultAlertFrom(r, "github", p.DefaultAlert)
		s.GitHub = p
	}
	if enabled(r, "gitea") {
		p := keep(old.Gitea)
		p.RepositoryURL = formStr(r, "gitea_repository_url")
		p.Token = formStr(r, "gitea_token")
		p.DefaultAlert = defaultAlertFrom(r, "gitea", p.DefaultAlert)
		s.Gitea = p
	}
	if enabled(r, "gitlab") {
		p := keep(old.GitLab)
		p.WebhookURL = formStr(r, "gitlab_webhook_url")
		p.AuthorizationKey = formStr(r, "gitlab_auth_key")
		p.Severity = formStr(r, "gitlab_severity")
		p.DefaultAlert = defaultAlertFrom(r, "gitlab", p.DefaultAlert)
		s.GitLab = p
	}
	if enabled(r, "matrix") {
		p := keep(old.Matrix)
		p.ServerURL = formStr(r, "matrix_homeserver_url")
		p.AccessToken = formStr(r, "matrix_access_token")
		p.InternalRoomID = formStr(r, "matrix_room_id")
		p.DefaultAlert = defaultAlertFrom(r, "matrix", p.DefaultAlert)
		s.Matrix = p
	}
	if enabled(r, "line") {
		p := keep(old.Line)
		p.ChannelAccessToken = formStr(r, "line_token")
		p.UserIDs = splitCSV(formStr(r, "line_user_ids"))
		p.DefaultAlert = defaultAlertFrom(r, "line", p.DefaultAlert)
		s.Line = p
	}
	if enabled(r, "twilio") {
		p := keep(old.Twilio)
		p.SID = formStr(r, "twilio_account_sid")
		p.Token = formStr(r, "twilio_auth_token")
		p.From = formStr(r, "twilio_from")
		p.To = formStr(r, "twilio_to")
		p.DefaultAlert = defaultAlertFrom(r, "twilio", p.DefaultAlert)
		s.Twilio = p
	}
	if enabled(r, "vonage") {
		p := keep(old.Vonage)
		p.APIKey = formStr(r, "vonage_api_key")
		p.APISecret = formStr(r, "vonage_api_secret")
		p.From = formStr(r, "vonage_from")
		p.To = splitCSV(formStr(r, "vonage_to"))
		p.DefaultAlert = defaultAlertFrom(r, "vonage", p.DefaultAlert)
		s.Vonage = p
	}
	if enabled(r, "plivo") {
		p := keep(old.Plivo)
		p.AuthID = formStr(r, "plivo_auth_id")
		p.AuthToken = formStr(r, "plivo_auth_token")
		p.From = formStr(r, "plivo_from")
		p.To = splitCSV(formStr(r, "plivo_to"))
		p.DefaultAlert = defaultAlertFrom(r, "plivo", p.DefaultAlert)
		s.Plivo = p
	}
	if enabled(r, "messagebird") {
		p := keep(old.Messagebird)
		p.AccessKey = formStr(r, "messagebird_access_key")
		p.Originator = formStr(r, "messagebird_originator")
		p.Recipients = formStr(r, "messagebird_recipients")
		p.DefaultAlert = defaultAlertFrom(r, "messagebird", p.DefaultAlert)
		s.Messagebird = p
	}
	if enabled(r, "sendgrid") {
		p := keep(old.SendGrid)
		p.APIKey = formStr(r, "sendgrid_api_key")
		p.From = formStr(r, "sendgrid_from")
		p.To = formStr(r, "sendgrid_to")
		p.DefaultAlert = defaultAlertFrom(r, "sendgrid", p.DefaultAlert)
		s.SendGrid = p
	}
	if enabled(r, "awsses") {
		p := keep(old.AwsSES)
		p.AccessKeyID = formStr(r, "awsses_access_key_id")
		p.SecretAccessKey = formStr(r, "awsses_secret_access_key")
		p.Region = formStr(r, "awsses_region")
		p.From = formStr(r, "awsses_from")
		p.To = formStr(r, "awsses_to")
		p.DefaultAlert = defaultAlertFrom(r, "awsses", p.DefaultAlert)
		s.AwsSES = p
	}
	if enabled(r, "signal") {
		p := keep(old.Signal)
		p.Number = formStr(r, "signal_number")
		p.Recipients = splitCSV(formStr(r, "signal_recipients"))
		p.APIURL = formStr(r, "signal_url")
		p.DefaultAlert = defaultAlertFrom(r, "signal", p.DefaultAlert)
		s.Signal = p
	}
	if enabled(r, "datadog") {
		p := keep(old.Datadog)
		p.APIKey = formStr(r, "datadog_api_key")
		p.Site = formStr(r, "datadog_site")
		p.Tags = splitCSV(formStr(r, "datadog_tags"))
		p.DefaultAlert = defaultAlertFrom(r, "datadog", p.DefaultAlert)
		s.Datadog = p
	}
	if enabled(r, "newrelic") {
		p := keep(old.NewRelic)
		p.InsertKey = formStr(r, "newrelic_insert_key")
		p.AccountID = formStr(r, "newrelic_account_id")
		p.DefaultAlert = defaultAlertFrom(r, "newrelic", p.DefaultAlert)
		s.NewRelic = p
	}
	if enabled(r, "splunk") {
		p := keep(old.Splunk)
		p.HECURL = formStr(r, "splunk_hec_url")
		p.HECToken = formStr(r, "splunk_hec_token")
		p.Source = formStr(r, "splunk_source")
		p.SourceType = formStr(r, "splunk_source_type")
		p.DefaultAlert = defaultAlertFrom(r, "splunk", p.DefaultAlert)
		s.Splunk = p
	}
	if enabled(r, "squadcast") {
		p := keep(old.Squadcast)
		p.WebhookURL = formStr(r, "squadcast_webhook_url")
		p.DefaultAlert = defaultAlertFrom(r, "squadcast", p.DefaultAlert)
		s.Squadcast = p
	}
	if enabled(r, "ilert") {
		p := keep(old.Ilert)
		p.IntegrationKey = formStr(r, "ilert_integration_key")
		p.DefaultAlert = defaultAlertFrom(r, "ilert", p.DefaultAlert)
		s.Ilert = p
	}
	if enabled(r, "incidentio") {
		p := keep(old.IncidentIO)
		p.URL = formStr(r, "incidentio_url")
		p.AuthToken = formStr(r, "incidentio_auth_token")
		p.DefaultAlert = defaultAlertFrom(r, "incidentio", p.DefaultAlert)
		s.IncidentIO = p
	}
	if enabled(r, "signl4") {
		p := keep(old.Signl4)
		p.TeamSecret = formStr(r, "signl4_team_secret")
		p.DefaultAlert = defaultAlertFrom(r, "signl4", p.DefaultAlert)
		s.Signl4 = p
	}
	if enabled(r, "homeassistant") {
		p := keep(old.HomeAssistant)
		p.URL = formStr(r, "homeassistant_url")
		p.Token = formStr(r, "homeassistant_token")
		p.DefaultAlert = defaultAlertFrom(r, "homeassistant", p.DefaultAlert)
		s.HomeAssistant = p
	}
	if enabled(r, "ifttt") {
		p := keep(old.IFTTT)
		p.WebhookKey = formStr(r, "ifttt_webhook_key")
		p.EventName = formStr(r, "ifttt_event_name")
		p.DefaultAlert = defaultAlertFrom(r, "ifttt", p.DefaultAlert)
		s.IFTTT = p
	}
	if enabled(r, "clickup") {
		p := keep(old.Clickup)
		p.ListID = formStr(r, "clickup_list_id")
		p.Token = formStr(r, "clickup_token")
		p.DefaultAlert = defaultAlertFrom(r, "clickup", p.DefaultAlert)
		s.Clickup = p
	}
	if enabled(r, "zulip") {
		p := keep(old.Zulip)
		p.Domain = formStr(r, "zulip_domain")
		p.BotEmail = formStr(r, "zulip_bot_email")
		p.BotAPIKey = formStr(r, "zulip_bot_api_key")
		p.ChannelID = formStr(r, "zulip_channel_id")
		p.Topic = formStr(r, "zulip_topic")
		p.DefaultAlert = defaultAlertFrom(r, "zulip", p.DefaultAlert)
		s.Zulip = p
	}
	// Webhook-only providers
	for _, wh := range []struct {
		key string
		old *configio.WebhookProvider
		dst **configio.WebhookProvider
	}{
		{"mattermost", old.Mattermost, &s.Mattermost},
		{"googlechat", old.GoogleChat, &s.GoogleChat},
		{"rocketchat", old.RocketChat, &s.RocketChat},
		{"n8n", old.N8n, &s.N8n},
		{"teams_workflows", old.Teams, &s.Teams},
		{"webex", old.Webex, &s.Webex},
		{"zapier", old.Zapier, &s.Zapier},
	} {
		if enabled(r, wh.key) {
			p := keep(wh.old)
			p.WebhookURL = formStr(r, wh.key+"_webhook_url")
			p.DefaultAlert = defaultAlertFrom(r, wh.key, p.DefaultAlert)
			*wh.dst = p
		}
	}

	if enabled(r, "custom") {
		p := keep(old.Custom)
		p.URL = formStr(r, "custom_url")
		p.Method = formStr(r, "custom_method")
		// Browsers submit line breaks as CRLF.
		p.Body = strings.ReplaceAll(r.FormValue("custom_body"), "\r\n", "\n")
		p.DefaultAlert = defaultAlertFrom(r, "custom", p.DefaultAlert)
		s.Custom = p
	}

	// A provider whose checkbox is off is dropped from the file. Say so out loud
	// instead of reporting a clean save the operator's data did not survive.
	if skipped := disabledButFilled(r); len(skipped) > 0 {
		h.flashErr(r, w, "not saved because the provider is disabled: "+strings.Join(skipped, ", ")+" — tick the toggle in the provider header, then save again")
	}

	if err := configio.Save(h.path(configio.AlertingFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "alerting saved")
	http.Redirect(w, r, "/admin/alerting", http.StatusFound)
}

// Fields the form always submits with a value — the enable checkbox, the
// thresholds, and the number/select inputs that render with a default (port,
// priority, method). They say nothing about whether the operator actually
// filled the provider in, so they don't count as data.
var ignoredFieldSuffixes = []string{
	"_enabled", "_failure_threshold", "_success_threshold", "_send_on_resolved",
	"_port", "_priority", "_method",
}

// providerPrefixes mirrors the blocks in AlertingPost. An unchecked checkbox is
// not submitted at all, so the disabled providers can only be found by walking a
// known list — keep this in sync when a provider is added above.
var providerPrefixes = []string{
	"ntfy", "slack", "discord", "telegram", "email", "pagerduty", "opsgenie",
	"pushover", "gotify", "github", "gitea", "gitlab", "matrix", "line", "twilio",
	"vonage", "plivo", "messagebird", "sendgrid", "awsses", "signal", "datadog",
	"newrelic", "splunk", "squadcast", "ilert", "incidentio", "signl4",
	"homeassistant", "ifttt", "clickup", "zulip", "mattermost", "googlechat",
	"rocketchat", "n8n", "teams_workflows", "webex", "zapier", "custom",
}

// disabledButFilled lists providers that carry form data while their enable
// checkbox is off — exactly the values AlertingPost silently discards.
func disabledButFilled(r *http.Request) []string {
	var out []string
	for _, prefix := range providerPrefixes {
		if enabled(r, prefix) {
			continue
		}
		if providerHasData(r, prefix) {
			out = append(out, prefix)
		}
	}
	sort.Strings(out)
	return out
}

func providerHasData(r *http.Request, prefix string) bool {
	for key, values := range r.Form {
		if !strings.HasPrefix(key, prefix+"_") || ignoredField(key) {
			continue
		}
		for _, v := range values {
			if strings.TrimSpace(v) != "" {
				return true
			}
		}
	}
	return false
}

func ignoredField(key string) bool {
	for _, suffix := range ignoredFieldSuffixes {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

func enabled(r *http.Request, prefix string) bool {
	return r.FormValue(prefix+"_enabled") == "on"
}

func formStr(r *http.Request, name string) string {
	return strings.TrimSpace(r.FormValue(name))
}

// keep returns the provider as the file has it, or a new one.
func keep[T any](p *T) *T {
	if p == nil {
		return new(T)
	}
	return p
}

// defaultAlertFrom applies the threshold fields to the default alert from the
// file. It stays nil when there was none and the form sets nothing: a
// default-alert changes how alerts behave, so saving must not invent one.
func defaultAlertFrom(r *http.Request, prefix string, da *configio.DefaultAlert) *configio.DefaultAlert {
	ft, _ := strconv.Atoi(formStr(r, prefix+"_failure_threshold"))
	st, _ := strconv.Atoi(formStr(r, prefix+"_success_threshold"))
	sor := r.FormValue(prefix+"_send_on_resolved") == "on"
	if da == nil {
		if ft == 0 && st == 0 && !sor {
			return nil
		}
		da = &configio.DefaultAlert{}
	}
	da.FailureThreshold = ft
	da.SuccessThreshold = st
	if sor || da.SendOnResolved != nil {
		da.SendOnResolved = &sor
	}
	return da
}
