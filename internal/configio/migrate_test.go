package configio

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const monolith = `# Kept with the section it describes.
x-common: &common
  interval: 1m
  conditions: ["[STATUS] == 200"]
debug: true
skip-invalid-config-update: true
web: {port: 8081, read-buffer-size: 16384}
storage: {type: sqlite, path: /data/data.db, caching: true, maximum-number-of-results: 200}
metrics: true
concurrency: 5
connectivity: {checker: {target: "1.1.1.1:53", interval: 60s}}
remote: {instances: [{endpoint-prefix: other, url: "https://other.example.org/api/v1/endpoints/statuses"}]}
security: {basic: {username: alice, password-bcrypt-base64: aGFzaA==}}
ui: {title: Status}
alerting: {slack: {webhook-url: "${SLACK_URL}"}}
endpoints:
  # The public API.
  - {<<: *common, name: api, group: core, url: "https://api.example.org"}
external-endpoints: [{name: backup, group: core, token: "${BACKUP_TOKEN}"}]
suites: [{name: flow, endpoints: [{<<: *common, name: login, url: "https://example.org/login"}]}]
tunneling: {bastion: {type: SSH, host: bastion.example.org, username: gatus, password: secret}}
announcements:
  - timestamp: 2026-01-02T03:04:05Z
    type: outage
    message: down
maintenance: {start: "23:00", duration: 1h}
`

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func parse(t *testing.T, s string) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := yaml.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// readSections returns what the .yaml files in dir say together, and in which
// file each top-level key is. A key in two files is an error: that is how Gatus
// ends up not starting.
func readSections(t *testing.T, dir string) (sections map[string]any, files map[string]string) {
	t.Helper()
	sections, files = map[string]any{}, map[string]string{}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range parse(t, string(raw)) {
			if other, ok := files[k]; ok {
				t.Errorf("%s is set in both %s and %s", k, other, filepath.Base(p))
			}
			sections[k], files[k] = v, filepath.Base(p)
		}
	}
	return sections, files
}

func TestMigrateCarriesEverySectionOver(t *testing.T) {
	dir := writeFiles(t, map[string]string{"config.yaml": monolith})
	if err := Migrate(dir); err != nil {
		t.Fatal(err)
	}
	got, files := readSections(t, dir)
	want := parse(t, monolith)
	for k := range want {
		if !reflect.DeepEqual(got[k], want[k]) {
			t.Errorf("%s = %v, want %v", k, got[k], want[k])
		}
	}
	if len(got) != len(want) {
		t.Errorf("sections = %v", files)
	}
	for key, file := range map[string]string{
		"external-endpoints": "external-endpoints.yaml", "suites": "suites.yaml", "tunneling": "tunneling.yaml",
		"security": "security.yaml", "connectivity": "core.yaml", "remote": "core.yaml",
	} {
		if files[key] != file {
			t.Errorf("%s is in %q, want %s", key, files[key], file)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "endpoints.yaml")); !strings.Contains(string(raw), "# The public API.") {
		t.Errorf("the comment is gone:\n%s", raw)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "config.yaml.bak")); string(raw) != monolith {
		t.Errorf("backup = %q", raw)
	}
}

func TestMigrateAddsToFilesThatExist(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"config.yaml": "metrics: true\nweb: {port: 8081}\nui: {title: Status}\n",
		"core.yaml":   "# mine\nstorage: {type: memory}\nweb: {port: 8081}\n",
	})
	if err := Migrate(dir); err != nil {
		t.Fatal(err)
	}
	got, _ := readSections(t, dir)
	want := parse(t, "{metrics: true, web: {port: 8081}, ui: {title: Status}, storage: {type: memory}}")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sections = %v, want %v", got, want)
	}
}

// Earlier versions put security into core.yaml.
func TestMigrateDoesNotSetAKeyTwice(t *testing.T) {
	const security = "security: {basic: {username: alice, password-bcrypt-base64: aGFzaA==}}\n"
	dir := writeFiles(t, map[string]string{"config.yaml": security, "core.yaml": security})
	if err := Migrate(dir); err != nil {
		t.Fatal(err)
	}
	if got, files := readSections(t, dir); len(got) != 1 {
		t.Errorf("sections = %v", files)
	}
}

func TestMigrateStopsWhenAFileSaysSomethingElse(t *testing.T) {
	in := map[string]string{
		"config.yaml":    "ui: {title: Status}\nendpoints: [{name: a, url: \"https://a.example.org\"}]\n",
		"endpoints.yaml": "endpoints: [{name: b, url: \"https://b.example.org\"}]\n",
	}
	dir := writeFiles(t, in)
	err := Migrate(dir)
	if err == nil || !strings.Contains(err.Error(), "endpoints.yaml") {
		t.Errorf("err = %v, want one that names endpoints.yaml", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != len(in) {
		t.Errorf("files = %v", entries)
	}
	for name, want := range in {
		if raw, _ := os.ReadFile(filepath.Join(dir, name)); string(raw) != want {
			t.Errorf("%s changed: %q", name, raw)
		}
	}
}

// A config.yaml left in place would set every key a second time.
func TestMigrateMovesConfigAwayWhenABackupExists(t *testing.T) {
	dir := writeFiles(t, map[string]string{"config.yaml": "ui: {title: new}\n", "config.yaml.bak": "ui: {title: old}\n"})
	if err := Migrate(dir); err != nil {
		t.Fatal(err)
	}
	readSections(t, dir)
	if raw, _ := os.ReadFile(filepath.Join(dir, "config.yaml.bak")); string(raw) != "ui: {title: old}\n" {
		t.Errorf("the old backup was overwritten: %q", raw)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "config.yaml.bak.1")); string(raw) != "ui: {title: new}\n" {
		t.Errorf("backup = %q", raw)
	}
}

func TestLoadKeysReadsTheFilesGatusReads(t *testing.T) {
	const doc = "endpoints: [{name: a}]\n"
	dir := writeFiles(t, map[string]string{"a.yaml": doc, "b.yml": doc, "c.yaml.bak": doc, "d.json": doc})
	for _, sub := range []string{"team", "..2026_01_02"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, "e.yaml"), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keys, err := LoadKeys(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, k := range keys {
		files = append(files, k.File)
	}
	if want := []string{"a.yaml", "b.yml", filepath.Join("team", "e.yaml")}; !reflect.DeepEqual(files, want) {
		t.Errorf("files = %v, want %v", files, want)
	}
}
