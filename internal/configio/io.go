package configio

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const (
	CoreFile              = "core.yaml"
	SecurityFile          = "security.yaml"
	UIFile                = "ui.yaml"
	AlertingFile          = "alerting.yaml"
	EndpointsFile         = "endpoints.yaml"
	ExternalEndpointsFile = "external-endpoints.yaml"
	SuitesFile            = "suites.yaml"
	TunnelingFile         = "tunneling.yaml"
	AnnouncementsFile     = "announcements.yaml"
	MaintenanceFile       = "maintenance.yaml"
)

// AllFiles are the config files this panel writes, in the order Advanced YAML
// shows them.
var AllFiles = []string{
	CoreFile, SecurityFile, UIFile, AlertingFile, EndpointsFile, ExternalEndpointsFile,
	SuitesFile, TunnelingFile, AnnouncementsFile, MaintenanceFile,
}

func Load(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(data) == 0 {
		return nil
	}
	return yaml.Unmarshal(data, v)
}

// loadPlain reads a file with its aliases and merge keys written out, so its
// parts can be moved or saved on their own. The result is always a document
// that holds a mapping, an empty one if there is nothing in the file.
func loadPlain(path string) (*yaml.Node, error) {
	// Rejects a document whose aliases refer to themselves or explode in size,
	// which plainNode would follow without end.
	var probe map[string]any
	if err := Load(path, &probe); err != nil {
		return nil, err
	}
	var root yaml.Node
	if err := Load(path, &root); err != nil {
		return nil, err
	}
	if root.Kind == 0 || root.Content[0].Kind != yaml.MappingNode {
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}, nil
	}
	return plainNode(&root), nil
}

// LoadPlain is Load for documents that keep parts as yaml.Node: an alias in one
// of them would otherwise point to an anchor that is not saved.
func LoadPlain(path string, v any) error {
	root, err := loadPlain(path)
	if err != nil {
		return err
	}
	return root.Decode(v)
}

func Save(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func LoadRaw(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(data), nil
}

func SaveRaw(path, content string) error {
	var probe any
	if err := yaml.Unmarshal([]byte(content), &probe); err != nil {
		return fmt.Errorf("invalid YAML: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
