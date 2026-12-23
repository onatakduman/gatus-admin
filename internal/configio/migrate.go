package configio

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// sectionFiles says which file a section of config.yaml moves to. Sections that
// are not listed go to core.yaml.
var sectionFiles = map[string]string{
	"ui":                 UIFile,
	"alerting":           AlertingFile,
	"endpoints":          EndpointsFile,
	"external-endpoints": ExternalEndpointsFile,
	"suites":             SuitesFile,
	"announcements":      AnnouncementsFile,
	"maintenance":        MaintenanceFile,
	"security":           SecurityFile,
	"tunneling":          TunnelingFile,
}

// Migrate splits config.yaml into the files this panel edits and keeps the
// original as a backup. Gatus merges all of them and does not start when two
// set the same key, so a section one of the files already has is not written
// again. If that file says something else, nothing is changed.
func Migrate(configDir string) error {
	monolithPath := filepath.Join(configDir, "config.yaml")
	if _, err := os.Stat(monolithPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	monolith, err := loadPlain(monolithPath)
	if err != nil {
		return fmt.Errorf("parse monolith: %w", err)
	}

	docs := map[string]*yaml.Node{}
	for _, name := range AllFiles {
		doc, err := loadPlain(filepath.Join(configDir, name))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		docs[name] = doc
	}

	changed := map[string]bool{}
	var conflicts []string
	sections := monolith.Content[0].Content
	for i := 0; i+1 < len(sections); i += 2 {
		key, value := sections[i], sections[i+1]
		found := false
		for _, name := range AllFiles {
			if cur := mapValue(docs[name].Content[0], key.Value); cur != nil {
				found = true
				if !sameValue(cur, value) {
					conflicts = append(conflicts, fmt.Sprintf("%s in %s", key.Value, name))
				}
			}
		}
		if found {
			continue
		}
		file, ok := sectionFiles[key.Value]
		if !ok {
			file = CoreFile
		}
		top := docs[file].Content[0]
		top.Content = append(top.Content, key, value)
		changed[file] = true
	}
	if len(conflicts) > 0 {
		return errors.New("nothing was changed: config.yaml differs from " + strings.Join(conflicts, ", ") +
			"; merge these by hand, delete them from config.yaml and try again")
	}

	for _, name := range AllFiles {
		if changed[name] {
			if err := Save(filepath.Join(configDir, name), docs[name]); err != nil {
				return err
			}
		}
	}
	bak, err := freeBackupName(monolithPath)
	if err != nil {
		return err
	}
	return os.Rename(monolithPath, bak)
}

// freeBackupName never returns the name of an existing file. Gatus only reads
// .yaml and .yml, so it ignores the backup.
func freeBackupName(path string) (string, error) {
	name := path + ".bak"
	for i := 1; ; i++ {
		if _, err := os.Lstat(name); os.IsNotExist(err) {
			return name, nil
		} else if err != nil {
			return "", err
		}
		name = fmt.Sprintf("%s.bak.%d", path, i)
	}
}

func sameValue(a, b *yaml.Node) bool {
	var x, y any
	return a.Decode(&x) == nil && b.Decode(&y) == nil && reflect.DeepEqual(x, y)
}
