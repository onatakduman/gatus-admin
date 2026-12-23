package configio

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// ── Security (basic + OIDC) ───────────────────────────────────────────────

type SecurityFileDoc struct {
	Security *Security      `yaml:"security,omitempty"`
	Extra    map[string]any `yaml:",inline"`
}

type Security struct {
	Basic *BasicAuth           `yaml:"basic,omitempty"`
	OIDC  *OIDC                `yaml:"oidc,omitempty"`
	Extra map[string]yaml.Node `yaml:",inline"`
}

type BasicAuth struct {
	Username string `yaml:"username"`
	// The bcrypt hash of the password, encoded with base64.URLEncoding.
	PasswordHash string               `yaml:"password-bcrypt-base64"`
	Extra        map[string]yaml.Node `yaml:",inline"`
}

type OIDC struct {
	IssuerURL       string               `yaml:"issuer-url"`
	RedirectURL     string               `yaml:"redirect-url"`
	ClientID        string               `yaml:"client-id"`
	ClientSecret    string               `yaml:"client-secret"`
	Scopes          []string             `yaml:"scopes"`
	AllowedSubjects []string             `yaml:"allowed-subjects,omitempty"`
	Extra           map[string]yaml.Node `yaml:",inline"`
}

// SecurityState is the security section as the panel works with it.
type SecurityState struct {
	Security Security
	// NotApplied is set when the settings come from keys an earlier version of
	// this panel wrote and Gatus does not accept: until they are saved again the
	// status page is not protected.
	NotApplied bool
	// LegacyPassword is the password such a file holds, in clear or as a bare
	// bcrypt hash. It has to be hashed and encoded before Gatus can use it.
	LegacyPassword string
	// Dropped describes settings with no equivalent in Gatus.
	Dropped []string
}

// legacySecurity is what earlier versions wrote.
type legacySecurity struct {
	Basic          *legacyBasic `yaml:"basic"`
	Authentication struct {
		Type  string       `yaml:"type"`
		Basic *legacyBasic `yaml:"basic"`
		OIDC  *OIDC        `yaml:"oidc"`
	} `yaml:"authentication"`
	Authorization struct {
		DefaultRole  string   `yaml:"default-role"`
		AdminGroups  []string `yaml:"admin-groups"`
		ViewerGroups []string `yaml:"viewer-groups"`
	} `yaml:"authorization"`
}

type legacyBasic struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// LoadSecurity reads the security section. Gatus merges every file in the
// config directory, and besides security.yaml the section can be in core.yaml:
// that is where earlier versions put it when migrating a config.yaml.
func LoadSecurity(securityPath, corePath string) (*SecurityState, error) {
	st := &SecurityState{}
	var legacy []legacySecurity
	for _, path := range []string{securityPath, corePath} {
		var doc SecurityFileDoc
		if err := Load(path, &doc); err != nil {
			return nil, err
		}
		if doc.Security == nil {
			continue
		}
		var old struct {
			Security legacySecurity `yaml:"security"`
		}
		if err := Load(path, &old); err != nil {
			return nil, err
		}
		legacy = append(legacy, old.Security)
		s := doc.Security
		if st.Security.Basic == nil && s.Basic != nil && s.Basic.PasswordHash != "" {
			delete(s.Basic.Extra, "password")
			st.Security.Basic = s.Basic
		}
		if st.Security.OIDC == nil {
			st.Security.OIDC = s.OIDC
		}
		for k, v := range s.Extra {
			if k == "authentication" || k == "authorization" {
				continue
			}
			if st.Security.Extra == nil {
				st.Security.Extra = map[string]yaml.Node{}
			}
			if _, ok := st.Security.Extra[k]; !ok {
				st.Security.Extra[k] = v
			}
		}
	}
	for _, l := range legacy {
		st.addLegacy(l)
	}
	return st, nil
}

func (st *SecurityState) addLegacy(l legacySecurity) {
	if r := l.Authorization.DefaultRole; r != "" {
		st.Dropped = append(st.Dropped, "default role: "+r)
	}
	if g := l.Authorization.AdminGroups; len(g) > 0 {
		st.Dropped = append(st.Dropped, "admin groups: "+strings.Join(g, ", "))
	}
	if g := l.Authorization.ViewerGroups; len(g) > 0 {
		st.Dropped = append(st.Dropped, "viewer groups: "+strings.Join(g, ", "))
	}
	if st.Security.Basic != nil || st.Security.OIDC != nil {
		return // Gatus reads these, so they are the settings in effect.
	}
	basic := l.Basic
	switch l.Authentication.Type {
	case "basic":
		basic = l.Authentication.Basic
	case "oidc":
		if l.Authentication.OIDC != nil {
			st.Security.OIDC = l.Authentication.OIDC
			st.NotApplied = true
			return
		}
	}
	if basic != nil && (basic.Username != "" || basic.Password != "") {
		st.Security.Basic = &BasicAuth{Username: basic.Username}
		st.LegacyPassword = basic.Password
		st.NotApplied = true
	}
}

// RemoveTopLevelKey deletes one section from a config file and leaves the rest
// as it is. A file without the section is not touched.
func RemoveTopLevelKey(path, key string) error {
	var root yaml.Node
	if err := Load(path, &root); err != nil || root.Kind == 0 {
		return err
	}
	if mapValue(root.Content[0], key) == nil {
		return nil
	}
	root = *plainNode(&root) // another section may refer to an anchor in this one
	removeKey(root.Content[0], key)
	return Save(path, &root)
}
