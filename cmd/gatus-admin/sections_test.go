package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── Core ─────────────────────────────────────────────────────────────────────

const fullCore = `x-tls: &tls {certificate-file: /certs/cert.pem, private-key-file: /certs/key.pem}
web:
  address: 127.0.0.1
  port: 8081
  read-buffer-size: 16384
  tls: *tls
storage:
  type: sqlite
  path: /data/data.db
  caching: true
  maximum-number-of-results: 200
  maximum-number-of-events: 75
security: {basic: {username: alice, password-bcrypt-base64: aGFzaA==}}
metrics: true
concurrency: 5
skip-invalid-config-update: true
connectivity: {checker: {target: "1.1.1.1:53", interval: 60s}}
`

func TestCoreKeepsWhatTheFormDoesNotShow(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"core.yaml": fullCore})
	b.mustLogin()
	b.save("/admin/core", "storage_type", nil)
	assertYAML(t, dir, "core.yaml", fullCore)
}

func TestCoreStillAppliesWhatTheFormShows(t *testing.T) {
	b, dir := startPanel(t, false, map[string]string{"core.yaml": fullCore})
	b.mustLogin()
	b.save("/admin/core", "storage_type", map[string]string{
		"web_address": "", "web_port": "9090", "storage_type": "memory", "storage_path": "", "concurrency": "7"})
	want := strings.NewReplacer("  address: 127.0.0.1\n", "", "8081", "9090", "sqlite", "memory",
		"  path: /data/data.db\n", "", "concurrency: 5", "concurrency: 7").Replace(fullCore)
	assertYAML(t, dir, "core.yaml", want)
}

func TestCoreKeepsAnUnlistedStorageType(t *testing.T) {
	const doc = `{storage: {type: "${STORAGE_TYPE}", path: "${STORAGE_PATH}"}}`
	b, dir := startPanel(t, false, map[string]string{"core.yaml": doc})
	b.mustLogin()
	b.save("/admin/core", "storage_type", nil)
	assertYAML(t, dir, "core.yaml", doc)
}

func TestEmptyCoreStaysEmpty(t *testing.T) {
	b, dir := startPanel(t, false, nil)
	b.mustLogin()
	b.save("/admin/core", "storage_type", nil)
	assertYAML(t, dir, "core.yaml", "{}")
}

// ── Advanced YAML ────────────────────────────────────────────────────────────

func TestAdvancedEditsEveryFileThePanelWrites(t *testing.T) {
	for file, content := range map[string]string{
		"security.yaml":           "security: {basic: {username: alice, password-bcrypt-base64: aGFzaA==}}",
		"external-endpoints.yaml": "external-endpoints: [{name: backup, token: a}]",
		"suites.yaml":             `suites: [{name: flow, endpoints: [{name: login, url: "https://example.org", conditions: ["[STATUS] == 200"]}]}]`,
		"tunneling.yaml":          "tunneling: {bastion: {type: SSH, host: bastion.example.org, username: gatus, password: secret}}",
	} {
		t.Run(file, func(t *testing.T) {
			b, dir := startPanel(t, false, nil)
			b.mustLogin()
			b.save("/admin/advanced", "/admin/advanced/"+file, map[string]string{"content": content})
			assertYAML(t, dir, file, content)
			b.save("/admin/advanced/"+file, `name="content"`, map[string]string{"content": content + " # again"})
			assertYAML(t, dir, file, content)
		})
	}
}

// ── Suites ───────────────────────────────────────────────────────────────────

const problemNotice = "Gatus does not start with this configuration"

func TestSuiteIsAddedWithItsFirstStep(t *testing.T) {
	b, dir := startPanel(t, false, nil)
	b.mustLogin()

	// Gatus does not start with a suite that lacks any of these.
	complete := map[string]string{"name": "flow", "group": "core", "context": "user=alice",
		"step_name": "login", "step_url": "https://example.org/login", "step_conditions": "[STATUS] == 200\n\n[RESPONSE_TIME] < 300"}
	for _, missing := range []string{"name", "step_name", "step_url", "step_conditions"} {
		edits := map[string]string{}
		for k, v := range complete {
			edits[k] = v
		}
		edits[missing] = " "
		body := b.save("/admin/suites", "step_url", edits)
		if !strings.Contains(body, "not added") || !strings.Contains(body, "user=alice") {
			t.Errorf("without %s: no message, or the form lost its values", missing)
		}
		if _, err := os.Stat(filepath.Join(dir, "suites.yaml")); err == nil {
			t.Fatalf("a suite without %s was saved", missing)
		}
	}

	b.save("/admin/suites", "step_url", complete)
	assertYAML(t, dir, "suites.yaml", `suites: [{name: flow, group: core, context: {user: alice}, endpoints: [
		{name: login, url: "https://example.org/login", conditions: ["[STATUS] == 200", "[RESPONSE_TIME] < 300"]}]}]`)
	if strings.Contains(b.get("/admin/suites"), problemNotice) {
		t.Error("a complete suite is reported as a problem")
	}
}

func TestSuiteWithoutStepsIsReported(t *testing.T) {
	b, _ := startPanel(t, false, map[string]string{"suites.yaml": "suites: [{name: flow, group: core, endpoints: []}]"})
	b.mustLogin()
	for _, path := range []string{"/admin/suites", "/admin/advanced"} {
		page := b.get(path)
		if !strings.Contains(page, problemNotice) || !strings.Contains(page, "core/flow has no endpoints") {
			t.Errorf("%s does not report the suite", path)
		}
	}
	if !strings.Contains(b.get("/admin/suites"), `href="/admin/advanced/suites.yaml"`) {
		t.Error("no link to the file that has to be edited")
	}
}

// ── Keys ─────────────────────────────────────────────────────────────────────

var keyFiles = map[string]string{
	"endpoints.yaml":          `endpoints: [{name: api, group: core, url: "https://api.example.org", conditions: ["[STATUS] == 200"]}, {name: web, group: core, url: "https://web.example.org", conditions: ["[STATUS] == 200"]}]`,
	"external-endpoints.yaml": `external-endpoints: [{name: backup, group: core, token: a}]`,
	"suites.yaml":             `suites: [{name: flow, group: core, endpoints: [{name: login, url: "https://example.org", conditions: ["[STATUS] == 200"]}]}]`,
	// Gatus reads every YAML file in the directory, not only the panel's own.
	"team.yml": `endpoints: [{name: team, group: core, url: "https://team.example.org", conditions: ["[STATUS] == 200"]}]`,
}

func unchanged(t *testing.T, dir string) {
	t.Helper()
	for file, want := range keyFiles {
		assertYAML(t, dir, file, want)
	}
}

func TestKeyCollisionsAreRefused(t *testing.T) {
	const url, conditions = "https://new.example.org", "[STATUS] == 200"
	pages := map[string]struct {
		path, marker string
		fields       func(name string) map[string]string
		taken        []string
	}{
		"endpoint": {"/admin/endpoints", `name="alert_0_type"`, func(n string) map[string]string {
			return map[string]string{"group": "Core", "name": n, "url": url, "conditions": conditions}
		}, []string{"API", "backup", "flow", "login", "team"}},
		"external endpoint": {"/admin/external-endpoints", "heartbeat_interval", func(n string) map[string]string {
			return map[string]string{"group": "Core", "name": n, "token": "t"}
		}, []string{"API", "backup", "flow", "login", "team"}},
		"suite": {"/admin/suites", "step_url", func(n string) map[string]string {
			return map[string]string{"group": "Core", "name": n, "step_name": "new", "step_url": url, "step_conditions": conditions}
		}, []string{"API", "backup", "Flow", "login", "team", "new"}},
		"step": {"/admin/suites", "step_url", func(n string) map[string]string {
			return map[string]string{"group": "Core", "name": "new", "step_name": n, "step_url": url, "step_conditions": conditions}
		}, []string{"API", "backup", "flow", "login", "team"}},
	}
	for kind, p := range pages {
		for _, name := range p.taken {
			t.Run(kind+" "+name, func(t *testing.T) {
				b, dir := startPanel(t, false, keyFiles)
				b.mustLogin()
				if body := b.save(p.path, p.marker, p.fields(name)); !strings.Contains(body, "same key") {
					t.Error("the page does not say why nothing was added")
				}
				unchanged(t, dir)
			})
		}
	}
}

func TestSameNameInAnotherGroupIsNoCollision(t *testing.T) {
	b, dir := startPanel(t, false, keyFiles)
	b.mustLogin()
	b.save("/admin/external-endpoints", "heartbeat_interval", map[string]string{"group": "other", "name": "api", "token": "t"})
	assertYAML(t, dir, "external-endpoints.yaml", `external-endpoints: [{name: backup, group: core, token: a}, {name: api, group: other, token: t}]`)
}

func TestRenamingAnEndpointChecksEveryFile(t *testing.T) {
	for _, name := range []string{"web", "backup", "flow", "login", "team"} {
		b, dir := startPanel(t, false, keyFiles)
		b.mustLogin()
		f := b.editForm("core", "api")
		f.fields.Set("name", name)
		if _, body := b.submit(f); !strings.Contains(body, "same key") {
			t.Errorf("%s: the page does not say why nothing was saved", name)
		}
		unchanged(t, dir)
	}

	// Its own key is not a collision, also when only the case changes.
	b, dir := startPanel(t, false, keyFiles)
	b.mustLogin()
	f := b.editForm("core", "api")
	f.fields.Set("name", "API")
	b.submit(f)
	assertYAML(t, dir, "endpoints.yaml", strings.Replace(keyFiles["endpoints.yaml"], "name: api", "name: API", 1))
}

func TestBulkImportSkipsCollisions(t *testing.T) {
	b, dir := startPanel(t, false, keyFiles)
	b.mustLogin()
	const added = `{name: new, group: core, url: "https://new.example.org", conditions: ["[STATUS] == 200"]}`
	body := b.save("/admin/endpoints/bulk", `name="yaml"`, map[string]string{
		"yaml": `[{name: backup, group: core, url: "https://b.example.org"}, {name: login, group: core, url: "https://l.example.org"}, ` + added + `]`})
	if !strings.Contains(body, "imported 1, skipped 2") || !strings.Contains(body, "same key") {
		t.Error("the page does not say what was skipped and why")
	}
	want := strings.TrimSuffix(keyFiles["endpoints.yaml"], "]") + ", " + added + "]"
	assertYAML(t, dir, "endpoints.yaml", want)
}

func TestExistingCollisionsAreReported(t *testing.T) {
	b, dir := startPanel(t, false, keyFiles)
	b.mustLogin()
	pages := []string{"/admin/endpoints", "/admin/external-endpoints", "/admin/suites", "/admin/advanced"}
	for _, p := range pages {
		if strings.Contains(b.get(p), problemNotice) {
			t.Errorf("%s reports a problem in a valid configuration", p)
		}
	}
	// The raw editor checks one file at a time, so it can create them.
	b.save("/admin/advanced", "/admin/advanced/external-endpoints.yaml", map[string]string{
		"content": `external-endpoints: [{name: Login, group: core, token: a}]`})
	for _, p := range pages {
		page := b.get(p)
		if !strings.Contains(page, problemNotice) || !strings.Contains(page, "core/Login") || !strings.Contains(page, "core/flow") {
			t.Errorf("%s does not report the collision", p)
		}
	}
	assertYAML(t, dir, "suites.yaml", keyFiles["suites.yaml"])
}

func TestSuiteNamesAreUniqueAcrossFilesAndGroups(t *testing.T) {
	files := map[string]string{"team.yml": strings.Replace(keyFiles["suites.yaml"], "flow", "shared", 1)}
	b, dir := startPanel(t, false, files)
	b.mustLogin()
	body := b.save("/admin/suites", "step_url", map[string]string{"group": "other", "name": "shared",
		"step_name": "a", "step_url": "https://a.example.org", "step_conditions": "[STATUS] == 200"})
	if !strings.Contains(body, "not added") {
		t.Error("the page does not say that the name is taken")
	}
	if _, err := os.Stat(filepath.Join(dir, "suites.yaml")); err == nil {
		t.Error("a second suite with the same name was saved")
	}
}
