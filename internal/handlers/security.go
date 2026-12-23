package handlers

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

const SecurityFile = "security.yaml"

func (h *Handlers) SecurityGet(w http.ResponseWriter, r *http.Request) {
	st, err := configio.LoadSecurity(h.path(SecurityFile), h.path(configio.CoreFile))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	authType := "none"
	if st.Security.OIDC != nil { // Gatus prefers it when both are set.
		authType = "oidc"
	} else if st.Security.Basic != nil {
		authType = "basic"
	}
	h.render(w, r, "security.html", map[string]any{"State": st, "AuthType": authType})
}

func (h *Handlers) SecurityPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	st, err := configio.LoadSecurity(h.path(SecurityFile), h.path(configio.CoreFile))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	doc := &configio.SecurityFileDoc{}
	if err := configio.Load(h.path(SecurityFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	doc.Security = nil

	// Gatus does not start with an incomplete section, so nothing is saved then.
	authType := formStr(r, "auth_type")
	switch authType {
	case "basic":
		err = applyBasic(r, st)
		doc.Security = &configio.Security{Basic: st.Security.Basic, Extra: st.Security.Extra}
	case "oidc":
		err = applyOIDC(r, st)
		if b := st.Security.Basic; b != nil && b.PasswordHash == "" {
			st.Security.Basic = nil
		}
		doc.Security = &st.Security
	case "none", "":
	default:
		err = errors.New("unknown authentication type")
	}
	if err != nil {
		h.renderStatus(w, r, http.StatusBadRequest, "security.html", map[string]any{
			"State": st, "AuthType": authType, "Error": err.Error(),
		})
		return
	}

	if err := configio.Save(h.path(SecurityFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Gatus does not start when two files set the same key.
	if err := configio.RemoveTopLevelKey(h.path(configio.CoreFile), "security"); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "security saved")
	http.Redirect(w, r, "/admin/security", http.StatusFound)
}

func applyBasic(r *http.Request, st *configio.SecurityState) error {
	b := keep(st.Security.Basic)
	st.Security.Basic = b
	b.Username = formStr(r, "basic_username")
	if b.Username == "" {
		return errors.New("enter a username")
	}
	if strings.Contains(b.Username, ":") {
		return errors.New("a username for basic auth cannot contain a colon")
	}
	password := r.FormValue("basic_password")
	if password == "" {
		if b.PasswordHash != "" {
			return nil
		}
		password = st.LegacyPassword
		if _, err := bcrypt.Cost([]byte(password)); err == nil {
			b.PasswordHash = base64.URLEncoding.EncodeToString([]byte(password))
			return nil
		}
	}
	if password == "" {
		return errors.New("enter a password")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return errors.New("the password can be at most 72 bytes long; enter a shorter one")
	}
	if err != nil {
		return err
	}
	b.PasswordHash = base64.URLEncoding.EncodeToString(hash)
	return nil
}

func applyOIDC(r *http.Request, st *configio.SecurityState) error {
	o := keep(st.Security.OIDC)
	st.Security.OIDC = o
	o.IssuerURL = formStr(r, "oidc_issuer_url")
	o.RedirectURL = formStr(r, "oidc_redirect_url")
	o.ClientID = formStr(r, "oidc_client_id")
	o.ClientSecret = formStr(r, "oidc_client_secret")
	o.Scopes = splitCSV(formStr(r, "oidc_scopes"))
	o.AllowedSubjects = splitCSV(formStr(r, "oidc_allowed_subjects"))
	if len(o.Scopes) == 0 {
		o.Scopes = []string{"openid"}
	}
	if o.IssuerURL == "" || o.ClientID == "" || o.ClientSecret == "" {
		return errors.New("OIDC needs an issuer URL, a client ID and a client secret")
	}
	if !strings.HasSuffix(o.RedirectURL, "/authorization-code/callback") {
		return errors.New("the redirect URL must end with /authorization-code/callback")
	}
	return nil
}
