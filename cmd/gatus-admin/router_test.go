package main

import (
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"

	"github.com/onatakduman/gatus-admin/internal/auth"
	"github.com/onatakduman/gatus-admin/internal/brand"
	"github.com/onatakduman/gatus-admin/internal/handlers"
	"github.com/onatakduman/gatus-admin/internal/web"
)

const testPassword = "correct horse battery staple"

// browser drives the panel the way a person does: it loads a page, picks a form
// out of the HTML and submits every field the page rendered. Tests therefore do
// not depend on route or field names, only on what the UI offers.
type browser struct {
	t       *testing.T
	client  *http.Client
	base    string
	headers map[string]string
}

type form struct {
	action string
	fields url.Values
}

// startPanel runs the real router. With tls=true it sits behind a proxy that
// terminates TLS and forwards plain HTTP, as Caddy does in the example stack;
// otherwise it is served over plain HTTP in DEV mode.
func startPanel(t *testing.T, tls bool, files map[string]string) (*browser, string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	secret := []byte("0123456789abcdef0123456789abcdef")
	dev := !tls
	h := &handlers.Handlers{
		ConfigDir:    dir,
		Tpl:          web.NewTemplates(false),
		Store:        auth.NewStore(secret, !dev),
		PasswordHash: string(hash),
		LoginLimiter: auth.NewLoginLimiter(),
		Dev:          dev,
		StatusURL:    "/",
		BrandStore:   brand.Store{RootDir: dir},
	}
	app := httptest.NewServer(newRouter(h, secret, dev))
	t.Cleanup(app.Close)

	base, client := app.URL, &http.Client{}
	if tls {
		proxy := httptest.NewTLSServer(tlsProxy(t, app.URL))
		t.Cleanup(proxy.Close)
		base, client = proxy.URL, proxy.Client()
	}
	client.Jar, _ = cookiejar.New(nil)
	return &browser{t: t, client: client, base: base, headers: map[string]string{}}, dir
}

// tlsProxy mimics Caddy: keep Host, overwrite the forwarding headers.
func tlsProxy(t *testing.T, target string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := http.NewRequest(r.Method, target+r.URL.RequestURI(), r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		out.Header = r.Header.Clone()
		out.Host = r.Host
		out.Header.Set("X-Forwarded-Proto", "https")
		if out.Header.Get("X-Forwarded-For") == "" {
			out.Header.Set("X-Forwarded-For", "203.0.113.7")
		}
		resp, err := http.DefaultTransport.RoundTrip(out)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

func (b *browser) do(req *http.Request) (int, string) {
	b.t.Helper()
	for k, v := range b.headers {
		req.Header.Set(k, v)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}

func (b *browser) get(path string) string {
	b.t.Helper()
	req, _ := http.NewRequest("GET", b.base+path, nil)
	code, body := b.do(req)
	if code != http.StatusOK {
		b.t.Fatalf("GET %s = %d: %s", path, code, body)
	}
	return body
}

func (b *browser) submit(f form) (int, string) {
	b.t.Helper()
	req, _ := http.NewRequest("POST", b.base+f.action, strings.NewReader(f.fields.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", b.base)
	req.Header.Set("Referer", b.base+"/admin")
	return b.do(req)
}

func (b *browser) login(password string) (int, string) {
	b.t.Helper()
	f := b.form(b.get("/admin/login"), "/admin/login")
	f.fields.Set("password", password)
	return b.submit(f)
}

func (b *browser) mustLogin() {
	b.t.Helper()
	code, body := b.login(testPassword)
	if code != http.StatusOK || !strings.Contains(body, "Existing endpoints") {
		b.t.Fatalf("login did not reach the panel: %d %s", code, body)
	}
}

var formRe = regexp.MustCompile(`(?s)<form.*?</form>`)

// form returns the first form on the page whose HTML contains marker, holding
// the values a browser would submit if nothing were touched.
func (b *browser) form(page, marker string) form {
	b.t.Helper()
	for _, src := range formRe.FindAllString(page, -1) {
		if strings.Contains(src, marker) {
			return parseForm(b.t, src)
		}
	}
	b.t.Fatalf("no form containing %q", marker)
	return form{}
}

func parseForm(t *testing.T, src string) form {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(src))
	d.Strict, d.AutoClose, d.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	f := form{fields: url.Values{}}
	var selectName, textarea, option, first string
	var chosen *string
	inOption, options := false, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return f
		}
		if err != nil {
			t.Fatalf("parse form: %v", err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			at := map[string]string{}
			for _, a := range el.Attr {
				at[a.Name.Local] = a.Value
			}
			switch el.Name.Local {
			case "form":
				f.action = at["action"]
			case "input":
				_, checked := at["checked"]
				if at["name"] == "" || (at["type"] == "checkbox" && !checked) {
					continue
				}
				v := at["value"]
				if at["type"] == "checkbox" && v == "" {
					v = "on"
				}
				f.fields.Add(at["name"], v)
			case "textarea":
				textarea = at["name"]
				f.fields.Set(textarea, "")
			case "select":
				selectName, chosen, options = at["name"], nil, 0
			case "option":
				inOption, option = true, ""
				if v, ok := at["value"]; ok {
					option, inOption = v, false
				}
				if _, ok := at["selected"]; ok {
					v := option
					chosen = &v
					if inOption {
						chosen = nil
						selectName += "\x00" // take the text that follows
					}
				}
				if options == 0 {
					first = option
				}
				options++
			}
		case xml.CharData:
			if textarea != "" {
				f.fields.Set(textarea, f.fields.Get(textarea)+string(el))
			}
			if inOption && strings.HasSuffix(selectName, "\x00") {
				v := string(el)
				chosen, selectName = &v, strings.TrimSuffix(selectName, "\x00")
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "textarea":
				textarea = ""
			case "option":
				inOption = false
			case "select":
				if chosen == nil {
					chosen = &first
				}
				f.fields.Set(selectName, *chosen)
			}
		}
	}
}

var rowRe = regexp.MustCompile(`(?s)<tr>.*?</tr>`)
var editRe = regexp.MustCompile(`href="(/admin/endpoints/[^"]*edit[^"]*)"`)

// row returns the endpoint table row holding both the name and the group.
func (b *browser) row(group, name string) string {
	b.t.Helper()
	for _, r := range rowRe.FindAllString(b.get("/admin/endpoints"), -1) {
		if strings.Contains(r, "<strong>"+html.EscapeString(name)+"</strong>") && strings.Contains(r, ">"+group+"</span>") {
			return r
		}
	}
	b.t.Fatalf("no row for %s/%s", group, name)
	return ""
}

func (b *browser) editForm(group, name string) form {
	b.t.Helper()
	m := editRe.FindStringSubmatch(b.row(group, name))
	if m == nil {
		b.t.Fatalf("no edit link for %s/%s", group, name)
	}
	return b.form(b.get(html.UnescapeString(m[1])), `name="conditions"`)
}

func readYAML(t *testing.T, dir, file string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	return parseYAML(t, string(raw))
}

func parseYAML(t *testing.T, s string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := yaml.Unmarshal([]byte(s), &out); err != nil {
		t.Fatalf("%v in:\n%s", err, s)
	}
	return out
}

func assertYAML(t *testing.T, dir, file, want string) {
	t.Helper()
	got, exp := readYAML(t, dir, file), parseYAML(t, want)
	if !reflect.DeepEqual(got, exp) {
		g, _ := yaml.Marshal(got)
		e, _ := yaml.Marshal(exp)
		t.Errorf("%s:\n--- got\n%s--- want\n%s", file, g, e)
	}
}

// ── Item 1: saving the edit form must not lose what it does not show ─────────

const fullEndpoint = `endpoints:
  - name: api
    group: core
    enabled: false
    url: https://example.org/health
    method: PATCH
    graphql: true
    interval: 30s
    always-run: true
    store:
      token: "[BODY].token"
    headers:
      Accept: application/json
    conditions:
      - "[STATUS] == 200"
      - "[RESPONSE_TIME] < 300"
    client:
      timeout: 10s
      insecure: true
      store-cookies: true
      oauth2:
        token-url: https://auth.example.org/token
        client-id: id
        client-secret: secret
        scopes: [read]
    ui:
      hide-url: true
      badge:
        response-time:
          thresholds: [50, 200, 300, 500, 750]
    dns:
      query-type: A
      query-name: example.org
    ssh:
      username: user
      private-key: key
    extra-labels:
      env: prod
    maintenance-windows:
      - start: "23:00"
        duration: 1h
        timezone: Europe/Istanbul
        every: [Monday]
    alerts:
      - type: ntfy
        enabled: true
        send-on-resolved: false
        description: down
        provider-override:
          topic: other
      - type: slack
`

func TestEditKeepsEverythingTheFormDoesNotShow(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"endpoints.yaml": fullEndpoint})
	b.mustLogin()

	if code, body := b.submit(b.editForm("core", "api")); code != 200 {
		t.Fatalf("save = %d %s", code, body)
	}
	assertYAML(t, dir, "endpoints.yaml", fullEndpoint)
}

func TestEditStillAppliesWhatTheFormShows(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"endpoints.yaml": fullEndpoint})
	b.mustLogin()

	f := b.editForm("core", "api")
	f.fields.Set("name", "api v2")
	f.fields.Set("group", "edge")
	f.fields.Set("url", "https://example.org/v2")
	f.fields.Set("method", "POST")
	f.fields.Set("interval", "1m")
	f.fields.Set("body", "{}")
	f.fields.Set("headers", "")
	f.fields.Set("conditions", "[STATUS] == 204")
	f.fields.Set("alert_0_type", "telegram") // another provider: its override no longer applies
	f.fields.Set("alert_1_type", "")
	b.submit(f)

	ep := readYAML(t, dir, "endpoints.yaml")["endpoints"].([]any)[0].(map[string]any)
	for k, want := range map[string]any{
		"name": "api v2", "group": "edge", "url": "https://example.org/v2", "method": "POST",
		"interval": "1m", "body": "{}", "headers": nil, "enabled": false, "always-run": true,
		"conditions": []any{"[STATUS] == 204"},
	} {
		if !reflect.DeepEqual(ep[k], want) {
			t.Errorf("%s = %v, want %v", k, ep[k], want)
		}
	}
	alerts := ep["alerts"].([]any)
	if len(alerts) != 1 {
		t.Fatalf("alerts = %v, want one", alerts)
	}
	if a := alerts[0].(map[string]any); a["type"] != "telegram" || a["provider-override"] != nil {
		t.Errorf("alert = %v", a)
	}
}

// ── Item 2: group + name identifies an endpoint ──────────────────────────────

const twins = `endpoints:
  - {name: web, group: alpha, url: "https://alpha.example.org"}
  - {name: web, group: beta, url: "https://beta.example.org", always-run: true}
`

func TestEditTouchesOnlyTheEndpointInItsGroup(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"endpoints.yaml": twins})
	b.mustLogin()

	f := b.editForm("beta", "web")
	if got := f.fields.Get("url"); got != "https://beta.example.org" {
		t.Errorf("edit form opened %s", got)
	}
	f.fields.Set("url", "https://changed.example.org")
	b.submit(f)
	assertYAML(t, dir, "endpoints.yaml", strings.Replace(twins, "beta.example.org", "changed.example.org", 1))
}

func TestDeleteTouchesOnlyTheEndpointInItsGroup(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"endpoints.yaml": twins})
	b.mustLogin()

	b.submit(b.form(b.row("beta", "web"), "delete"))
	assertYAML(t, dir, "endpoints.yaml", "endpoints:\n  - {name: web, group: alpha, url: \"https://alpha.example.org\"}\n")
}

func TestSameNameCanBeAddedToAnotherGroup(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"endpoints.yaml": twins})
	b.mustLogin()
	csrf := b.editForm("beta", "web").fields.Get("gorilla.csrf.Token")

	names := func() string {
		var out []string
		for _, e := range readYAML(t, dir, "endpoints.yaml")["endpoints"].([]any) {
			m := e.(map[string]any)
			out = append(out, fmt.Sprintf("%v/%v", m["group"], m["name"]))
		}
		return strings.Join(out, " ")
	}
	b.submit(form{"/admin/endpoints", url.Values{"gorilla.csrf.Token": {csrf}, "group": {"gamma"}, "url": {"https://g.example.org"}, "name": {"web"}}})
	if got, want := names(), "alpha/web beta/web gamma/web"; got != want {
		t.Errorf("after add: %s, want %s", got, want)
	}
	b.submit(form{"/admin/endpoints/bulk", url.Values{"gorilla.csrf.Token": {csrf}, "yaml": {
		"- {name: web, group: delta, url: \"https://d.example.org\"}\n- {name: WEB, group: delta, url: \"https://dup.example.org\"}\n"}}})
	// Gatus compares lower-cased keys, so delta/WEB would stop it from starting.
	if got, want := names(), "alpha/web beta/web gamma/web delta/web"; got != want {
		t.Errorf("after bulk: %s, want %s", got, want)
	}
}

func TestEditRefusesToCollideWithAnotherEndpoint(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"endpoints.yaml": twins})
	b.mustLogin()

	f := b.editForm("beta", "web")
	f.fields.Set("group", "Alpha")
	if _, body := b.submit(f); !strings.Contains(body, "already exists") {
		t.Error("the operator is not told why the save was refused")
	}
	assertYAML(t, dir, "endpoints.yaml", twins)
}

func TestEndpointWithURLCharactersInItsNameCanBeEdited(t *testing.T) {
	const doc = `endpoints: [{name: "a/b?c#d & 100%", group: "x", url: "https://example.org"}]`
	b, dir := startPanel(t, false, map[string]string{"endpoints.yaml": doc})
	b.mustLogin()

	f := b.editForm("x", "a/b?c#d & 100%")
	f.fields.Set("url", "https://changed.example.org")
	b.submit(f)
	assertYAML(t, dir, "endpoints.yaml", strings.Replace(doc, "example.org", "changed.example.org", 1))
}

// ── Item 3: providers the page has no form for ───────────────────────────────

const alerting = `alerting:
  n8n:
    webhook-url: https://n8n.example.org/hook
    default-alert: {enabled: true, send-on-resolved: true}
  resend:
    api-key: re_123
    from: a@example.org
    to: b@example.org
  aws-ses:
    region: eu-central-1
    from: a@example.org
    to: b@example.org
`

func TestAlertingSaveKeepsUnknownProviders(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"alerting.yaml": alerting})
	b.mustLogin()

	f := b.form(b.get("/admin/alerting"), "n8n_enabled")
	b.submit(f)
	assertYAML(t, dir, "alerting.yaml", alerting)

	// A provider the page does show is still removed by unticking it.
	f.fields.Del("n8n_enabled")
	b.submit(f)
	got := readYAML(t, dir, "alerting.yaml")["alerting"].(map[string]any)
	if got["n8n"] != nil || got["resend"] == nil || got["aws-ses"] == nil {
		t.Errorf("after disabling n8n: %v", got)
	}
}

// ── Item 4: failed logins are limited ────────────────────────────────────────

func TestLoginLimitCannotBeEscapedWithHeaders(t *testing.T) {
	b, _ := startPanel(t, true, nil)
	refusedAt := 0
	for i := 1; i <= 100 && refusedAt == 0; i++ {
		ip := fmt.Sprintf("198.51.100.%d", i)
		b.headers = map[string]string{"X-Forwarded-For": ip, "X-Real-IP": ip, "True-Client-IP": ip}
		if code, _ := b.login("wrong"); code == http.StatusTooManyRequests {
			refusedAt = i
		}
	}
	if refusedAt == 0 {
		t.Fatal("100 wrong passwords were all evaluated")
	}
}

func TestLoginLimitPerClient(t *testing.T) {
	b, _ := startPanel(t, true, nil)
	refusedAt := 0
	for i := 1; i <= 10 && refusedAt == 0; i++ {
		// Rotating headers the proxy never sets must not give a fresh budget.
		b.headers = map[string]string{"X-Real-IP": fmt.Sprintf("198.51.100.%d", i), "True-Client-IP": fmt.Sprintf("198.51.100.%d", i)}
		code, body := b.login("wrong")
		if code == http.StatusTooManyRequests {
			refusedAt = i
			if !strings.Contains(body, "too many failed") {
				t.Errorf("no explanation on the page: %s", body)
			}
		}
	}
	if refusedAt != 6 {
		t.Fatalf("refused at attempt %d, want 6", refusedAt)
	}
	if code, _ := b.login(testPassword); code != http.StatusTooManyRequests {
		t.Errorf("a locked client can still test passwords: %d", code)
	}
	// Someone else is not locked out by it.
	b.headers = map[string]string{"X-Forwarded-For": "203.0.113.99"}
	b.mustLogin()
}

// ── Item 5: CSRF origin checks behind a TLS proxy and in DEV mode ────────────

func TestFormsWorkInBothDeployments(t *testing.T) {
	for name, tls := range map[string]bool{"behind TLS proxy": true, "DEV over HTTP": false} {
		t.Run(name, func(t *testing.T) {
			b, dir := startPanel(t, tls, map[string]string{"endpoints.yaml": twins})
			b.mustLogin()
			f := b.editForm("alpha", "web")
			f.fields.Set("interval", "7m")
			if code, body := b.submit(f); code != 200 {
				t.Fatalf("save = %d %s", code, body)
			}
			ep := readYAML(t, dir, "endpoints.yaml")["endpoints"].([]any)[0].(map[string]any)
			if ep["interval"] != "7m" {
				t.Errorf("interval = %v", ep["interval"])
			}
		})
	}
}

func TestCrossOriginPostIsRefused(t *testing.T) {
	for name, tls := range map[string]bool{"behind TLS proxy": true, "DEV over HTTP": false} {
		t.Run(name, func(t *testing.T) {
			b, _ := startPanel(t, tls, map[string]string{"endpoints.yaml": twins})
			b.mustLogin()
			f := b.editForm("alpha", "web")
			b.headers = map[string]string{"Origin": "https://evil.example.org"}
			if code, _ := b.submit(f); code != http.StatusForbidden {
				t.Errorf("cross-origin save with a valid token = %d, want 403", code)
			}
		})
	}
}
