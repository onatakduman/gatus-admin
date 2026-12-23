package configio

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

// Kinds of things Gatus identifies by a key. They share one namespace.
const (
	KindEndpoint         = "endpoint"
	KindExternalEndpoint = "external endpoint"
	KindSuite            = "suite"
	KindStep             = "step" // an endpoint inside a suite
)

// Keyed is something in the configuration that Gatus gives a key.
type Keyed struct {
	Kind  string
	Group string // for a step, the group of its suite
	Name  string
	Suite string // the suite a step belongs to
	File  string // relative to the config directory
	Steps int    // how many endpoints a suite has
}

func (k Keyed) Key() string { return EndpointKey(k.Group, k.Name) }

func (k Keyed) String() string {
	s := "the " + k.Kind + " " + label(k.Group, k.Name)
	if k.Kind == KindStep {
		s += " of the suite " + label(k.Group, k.Suite)
	}
	return s
}

func label(group, name string) string {
	if group == "" {
		return name
	}
	return group + "/" + name
}

type Keys []Keyed

// Find returns the first item with the key Gatus builds from group and name.
func (ks Keys) Find(group, name string) (Keyed, bool) {
	key := EndpointKey(group, name)
	i := slices.IndexFunc(ks, func(k Keyed) bool { return k.Key() == key })
	if i < 0 {
		return Keyed{}, false
	}
	return ks[i], true
}

// FindSuite returns the first suite with exactly this name. Gatus refuses the
// same suite name in two groups.
func (ks Keys) FindSuite(name string) (Keyed, bool) {
	i := slices.IndexFunc(ks, func(k Keyed) bool { return k.Kind == KindSuite && k.Name == name })
	if i < 0 {
		return Keyed{}, false
	}
	return ks[i], true
}

// WithoutEndpoint drops one endpoint of endpoints.yaml: the one being edited.
func (ks Keys) WithoutEndpoint(group, name string) Keys {
	i := slices.IndexFunc(ks, func(k Keyed) bool {
		return k.Kind == KindEndpoint && k.File == EndpointsFile && k.Group == group && k.Name == name
	})
	if i < 0 {
		return ks
	}
	return slices.Delete(slices.Clone(ks), i, i+1)
}

// LoadKeys lists what has a key in all files Gatus merges: every .yaml and .yml
// file in the config directory and below.
func LoadKeys(configDir string) (Keys, error) {
	type item struct {
		Name  string `yaml:"name"`
		Group string `yaml:"group"`
	}
	var keys Keys
	err := filepath.WalkDir(configDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil // Gatus skips these too.
		}
		if ext := filepath.Ext(path); ext != ".yaml" && ext != ".yml" {
			return nil
		}
		file, err := filepath.Rel(configDir, path)
		if err != nil {
			return err
		}
		if strings.Contains(file, "..") {
			return nil // Neither does Gatus read the copies in a Kubernetes volume.
		}
		var doc struct {
			Endpoints         []item `yaml:"endpoints"`
			ExternalEndpoints []item `yaml:"external-endpoints"`
			Suites            []struct {
				Name      string `yaml:"name"`
				Group     string `yaml:"group"`
				Endpoints []item `yaml:"endpoints"`
			} `yaml:"suites"`
		}
		if err := Load(path, &doc); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		for _, e := range doc.Endpoints {
			keys = append(keys, Keyed{Kind: KindEndpoint, Group: e.Group, Name: e.Name, File: file})
		}
		for _, e := range doc.ExternalEndpoints {
			keys = append(keys, Keyed{Kind: KindExternalEndpoint, Group: e.Group, Name: e.Name, File: file})
		}
		for _, s := range doc.Suites {
			keys = append(keys, Keyed{Kind: KindSuite, Group: s.Group, Name: s.Name, File: file, Steps: len(s.Endpoints)})
			for _, e := range s.Endpoints {
				keys = append(keys, Keyed{Kind: KindStep, Group: s.Group, Name: e.Name, Suite: s.Name, File: file})
			}
		}
		return nil
	})
	return keys, err
}

// Problems describes the key collisions and incomplete suites that keep Gatus
// from starting. Checked against Gatus v5.38.0, which also counts disabled
// items.
func (ks Keys) Problems() []string {
	var out []string
	for i, k := range ks {
		if k.Kind == KindSuite && k.Steps == 0 {
			out = append(out, fmt.Sprintf("%s has no endpoints (%s)", k, k.File))
		}
		if other, ok := ks[:i].Find(k.Group, k.Name); ok {
			out = append(out, fmt.Sprintf("%s (%s) has the same key as %s (%s)", k, k.File, other, other.File))
		} else if k.Kind == KindSuite {
			if other, ok := ks[:i].FindSuite(k.Name); ok {
				out = append(out, fmt.Sprintf("%s (%s) has the same name as %s (%s)", k, k.File, other, other.File))
			}
		}
	}
	return out
}
