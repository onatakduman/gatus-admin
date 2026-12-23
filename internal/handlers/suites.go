package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

func (h *Handlers) SuitesList(w http.ResponseWriter, r *http.Request) {
	h.renderSuites(w, r, http.StatusOK, url.Values{"step_conditions": {"[STATUS] == 200"}}, nil)
}

// renderSuites shows the page with form as the content of the "add" form.
func (h *Handlers) renderSuites(w http.ResponseWriter, r *http.Request, status int, form url.Values, formErr error) {
	doc := &configio.SuitesFileDoc{}
	if err := configio.Load(h.path(configio.SuitesFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := map[string]any{"Suites": doc.Suites, "Form": form, "Problems": h.problems()}
	if formErr != nil {
		data["Error"] = formErr.Error()
	}
	h.renderStatus(w, r, status, "suites.html", data)
}

func (h *Handlers) SuiteCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s, err := parseSuiteForm(r)
	if err == nil {
		err = h.checkSuite(s)
	}
	if err != nil {
		h.renderSuites(w, r, http.StatusBadRequest, r.PostForm, err)
		return
	}
	doc := &configio.SuitesFileDoc{}
	if err := configio.Load(h.path(configio.SuitesFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	doc.Suites = append(doc.Suites, s)
	if err := configio.Save(h.path(configio.SuitesFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "suite added: "+endpointLabel(s.Group, s.Name)+" (add more steps via Advanced YAML)")
	http.Redirect(w, r, "/admin/suites", http.StatusFound)
}

// parseSuiteForm reads a suite and its first step. Gatus does not start with a
// suite that has no endpoint, or with an endpoint that has no condition.
func parseSuiteForm(r *http.Request) (configio.Suite, error) {
	s := configio.Suite{
		Name:     formStr(r, "name"),
		Group:    formStr(r, "group"),
		Interval: formStr(r, "interval"),
		Timeout:  formStr(r, "timeout"),
	}
	// Context as multi-line key=value input
	for _, line := range strings.Split(r.FormValue("context"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if s.Context == nil {
			s.Context = map[string]any{}
		}
		s.Context[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	step := configio.Endpoint{Name: formStr(r, "step_name"), URL: formStr(r, "step_url")}
	for _, c := range strings.Split(r.FormValue("step_conditions"), "\n") {
		if c = strings.TrimSpace(c); c != "" {
			step.Conditions = append(step.Conditions, c)
		}
	}
	s.Endpoints = []configio.Endpoint{step}
	if s.Name == "" {
		return s, errors.New("enter a name")
	}
	if step.Name == "" || step.URL == "" || len(step.Conditions) == 0 {
		return s, errors.New("the first step needs a name, a URL and at least one condition")
	}
	return s, nil
}

// checkSuite fails when the suite or one of its steps collides with something
// that exists, or with each other.
func (h *Handlers) checkSuite(s configio.Suite) error {
	keys, err := configio.LoadKeys(h.ConfigDir)
	if err != nil {
		return err
	}
	if err := keyTaken(keys, s.Group, s.Name); err != nil {
		return err
	}
	// Unlike endpoints, Gatus refuses the same suite name in two groups.
	if other, ok := keys.FindSuite(s.Name); ok {
		return fmt.Errorf("%s already has this name, and suite names must be unique across groups", other)
	}
	for _, e := range s.Endpoints {
		if configio.EndpointKey(s.Group, e.Name) == configio.EndpointKey(s.Group, s.Name) {
			return errors.New("the suite and its step would get the same key in Gatus; give them different names")
		}
		if err := keyTaken(keys, s.Group, e.Name); err != nil {
			return fmt.Errorf("the step %w", err)
		}
	}
	return nil
}

func (h *Handlers) SuiteDelete(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	group, name := r.FormValue("group"), r.FormValue("name")
	doc := &configio.SuitesFileDoc{}
	if err := configio.Load(h.path(configio.SuitesFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	idx := slices.IndexFunc(doc.Suites, func(s configio.Suite) bool {
		return s.Group == group && s.Name == name
	})
	if idx < 0 {
		http.NotFound(w, r)
		return
	}
	doc.Suites = slices.Delete(doc.Suites, idx, idx+1)
	if err := configio.Save(h.path(configio.SuitesFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "suite deleted: "+endpointLabel(group, name))
	http.Redirect(w, r, "/admin/suites", http.StatusFound)
}
