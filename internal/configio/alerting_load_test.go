package configio

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAlertingAcceptsFilesWithoutProviders(t *testing.T) {
	for _, content := range []string{"", "# only a comment\n", "---\n", "~\n", "alerting:\n", "alerting: {slack: }\n", "alerting: {ntfy: {server-url: }}\n"} {
		if _, moved, err := LoadAlerting(write(t, content)); err != nil || moved != nil {
			t.Errorf("%q: moved %v, error %v", content, moved, err)
		}
		if err := RemoveTopLevelKey(write(t, content), "security"); err != nil {
			t.Errorf("%q: remove key: %v", content, err)
		}
	}
	if _, _, err := LoadAlerting(filepath.Join(t.TempDir(), "missing.yaml")); err != nil {
		t.Errorf("missing file: %v", err)
	}
	if _, _, err := LoadAlerting(write(t, "alerting: &a {custom: {client: *a}}")); err == nil {
		t.Error("an alias to itself is accepted")
	}
}

func TestLoadAlertingWritesOutAnchors(t *testing.T) {
	path := write(t, `x-base: &base {insecure: true, timeout: 5s}
alerting:
  email:
    from: a@example.org
    client: {<<: *base, timeout: 9s}
`)
	doc, _, err := LoadAlerting(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, doc); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Alerting struct {
			Email struct {
				Client map[string]any `yaml:"client"`
			} `yaml:"email"`
		} `yaml:"alerting"`
	}
	data, _ := os.ReadFile(path)
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	want := map[string]any{"insecure": true, "timeout": "9s"}
	if !reflect.DeepEqual(got.Alerting.Email.Client, want) {
		t.Errorf("client = %v, want %v\n%s", got.Alerting.Email.Client, want, data)
	}
}

func TestRemoveTopLevelKeyKeepsTheRest(t *testing.T) {
	path := write(t, "# core\nweb: {port: 8080}\nsecurity: {basic: &b {username: a}}\nx-copy: *b\n")
	if err := RemoveTopLevelKey(path, "security"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if want := "# core\nweb: {port: 8080}\nx-copy: {username: a}\n"; string(data) != want {
		t.Errorf("got\n%s\nwant\n%s", data, want)
	}
}
