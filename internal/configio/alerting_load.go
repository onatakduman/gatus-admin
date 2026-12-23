package configio

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Earlier versions of this panel wrote some provider settings under keys Gatus
// does not read. legacyAlertingKeys maps them to the right ones.
var legacyAlertingKeys = map[string][][2]string{
	"ntfy":     {{"server-url", "url"}},
	"twilio":   {{"account-sid", "sid"}, {"auth-token", "token"}},
	"matrix":   {{"homeserver-url", "server-url"}, {"room-id", "internal-room-id"}},
	"line":     {{"token", "channel-access-token"}, {"user-id", "user-ids"}},
	"zulip":    {{"api-url", "domain"}, {"api-key", "bot-api-key"}, {"bot-name", "bot-email"}, {"to", "topic"}},
	"newrelic": {{"api-key", "insert-key"}},
	"ilert":    {{"api-key", "integration-key"}},
	"signal":   {{"url", "api-url"}},
	"splunk":   {{"source-type", "sourcetype"}},
}

// deadAlertingKeys were written by earlier versions too, but Gatus has nothing
// they could be moved to.
var deadAlertingKeys = map[string][]string{
	"slack":       {"channel", "bot-name"},
	"pagerduty":   {"severity", "auto-resolve"},
	"squadcast":   {"routing-key"},
	"matrix":      {"user-id", "password", "msgtype"},
	"incident-io": {"routing-key"},
	"ilert":       {"incident-key"},
	"zulip":       {"organization"},
}

var digits = regexp.MustCompile(`^[0-9]+$`)

// UnreadAlertingKeys lists the keys in extra that an earlier version wrote for
// the provider and that Gatus ignores.
func UnreadAlertingKeys(provider string, extra map[string]yaml.Node) []string {
	var out []string
	for _, k := range deadAlertingKeys[provider] {
		if _, ok := extra[k]; ok {
			out = append(out, k)
		}
	}
	for _, k := range legacyAlertingKeys[provider] {
		if _, ok := extra[k[0]]; ok {
			out = append(out, k[0])
		}
	}
	return out
}

// LoadAlerting reads alerting.yaml and moves values saved under the old, wrong
// keys to the ones Gatus reads. moved describes each value that changed place;
// the file itself only changes when the document is saved.
func LoadAlerting(path string) (doc *FullAlertingFileDoc, moved []string, err error) {
	doc = &FullAlertingFileDoc{}
	// Rejects a document whose aliases refer to themselves or explode in size,
	// which plainNode would follow without end.
	var probe any
	if err := Load(path, &probe); err != nil {
		return nil, nil, err
	}
	var root yaml.Node
	if err := Load(path, &root); err != nil || root.Kind == 0 {
		return doc, nil, err
	}
	root = *plainNode(&root)
	if alerting := mapValue(root.Content[0], "alerting"); alerting != nil {
		moved = moveLegacyAlertingKeys(alerting)
	}
	if err := root.Decode(doc); err != nil {
		return nil, nil, err
	}
	return doc, moved, nil
}

func moveLegacyAlertingKeys(alerting *yaml.Node) (moved []string) {
	if mapValue(alerting, "aws-ses") == nil && renameKey(alerting, "awsses", "aws-ses") {
		moved = append(moved, "awsses → aws-ses")
	}
	for i := 0; i+1 < len(alerting.Content); i += 2 {
		name, cfg := alerting.Content[i].Value, alerting.Content[i+1]
		for _, k := range legacyAlertingKeys[name] {
			from, to := k[0], k[1]
			old := mapValue(cfg, from)
			if old == nil || old.Kind != yaml.ScalarNode || old.Value == "" {
				continue
			}
			value := old.Value
			if name == "zulip" {
				switch from {
				case "api-url": // Gatus wants the bare host and adds the path itself.
					if u, err := url.Parse(value); err == nil && u.Host != "" {
						value = u.Host
					}
				case "to":
					if digits.MatchString(value) {
						to = "channel-id"
					}
				}
			}
			// A value under the right key is what Gatus has been using; it stays,
			// and so does the one it ignores.
			if cur := mapValue(cfg, to); cur != nil {
				if cur.Kind != yaml.ScalarNode || cur.Value != "" {
					continue
				}
				removeKey(cfg, to)
			}
			old.Value = value
			renameKey(cfg, from, to)
			moved = append(moved, fmt.Sprintf("%s.%s → %s.%s", name, from, name, to))
		}
		if name == "vonage" || name == "plivo" {
			if to := mapValue(cfg, "to"); to != nil && to.Kind == yaml.ScalarNode && to.Value != "" {
				moved = append(moved, name+".to → a list of numbers")
			}
		}
	}
	return moved
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func renameKey(m *yaml.Node, from, to string) bool {
	if m.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == from {
			m.Content[i].Value = to
			return true
		}
	}
	return false
}

func removeKey(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

// plainNode copies a node with its aliases and merge keys (<<) written out, so a
// part of the document can be saved without the anchors it referred to.
func plainNode(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return plainNode(n.Alias)
	}
	c := *n
	c.Anchor, c.Alias, c.Content = "", nil, nil
	if n.Kind != yaml.MappingNode {
		for _, child := range n.Content {
			c.Content = append(c.Content, plainNode(child))
		}
		return &c
	}
	var merged []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := plainNode(n.Content[i]), plainNode(n.Content[i+1])
		if k.ShortTag() != "!!merge" {
			c.Content = append(c.Content, k, v)
		} else if v.Kind == yaml.SequenceNode {
			merged = append(merged, v.Content...)
		} else {
			merged = append(merged, v)
		}
	}
	for _, m := range merged {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if mapValue(&c, m.Content[i].Value) == nil {
				c.Content = append(c.Content, m.Content[i], m.Content[i+1])
			}
		}
	}
	return &c
}

// StringList is a list that earlier versions of this panel saved as one
// comma-separated string. It accepts both and is written as a list.
type StringList []string

func (l *StringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return n.Decode((*[]string)(l))
	}
	*l = nil
	if n.ShortTag() == "!!null" {
		return nil
	}
	for _, s := range strings.Split(n.Value, ",") {
		if s = strings.TrimSpace(s); s != "" {
			*l = append(*l, s)
		}
	}
	return nil
}
