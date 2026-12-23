package handlers

import (
	"net/http"
	"slices"
	"strings"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

const ExternalEndpointsFile = "external-endpoints.yaml"

func (h *Handlers) ExternalList(w http.ResponseWriter, r *http.Request) {
	doc := &configio.ExternalEndpointsFileDoc{}
	if err := configio.Load(h.path(ExternalEndpointsFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, r, "external_endpoints.html", map[string]any{
		"Endpoints": doc.ExternalEndpoints,
	})
}

func (h *Handlers) ExternalCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	token := strings.TrimSpace(r.FormValue("token"))
	if name == "" || token == "" {
		h.flashErr(r, w, "name and token are required")
		http.Redirect(w, r, "/admin/external-endpoints", http.StatusFound)
		return
	}
	doc := &configio.ExternalEndpointsFileDoc{}
	if err := configio.Load(h.path(ExternalEndpointsFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	group := strings.TrimSpace(r.FormValue("group"))
	for _, e := range doc.ExternalEndpoints {
		if e.Key() == configio.EndpointKey(group, name) {
			h.flashErr(r, w, "not added: "+endpointLabel(e.Group, e.Name)+" already exists")
			http.Redirect(w, r, "/admin/external-endpoints", http.StatusFound)
			return
		}
	}
	ee := configio.ExternalEndpoint{
		Name:  name,
		Group: group,
		Token: token,
	}
	if hb := strings.TrimSpace(r.FormValue("heartbeat_interval")); hb != "" {
		ee.Heartbeat = &configio.Heartbeat{Interval: hb}
	}
	doc.ExternalEndpoints = append(doc.ExternalEndpoints, ee)
	if err := configio.Save(h.path(ExternalEndpointsFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "external endpoint added: "+endpointLabel(group, name))
	http.Redirect(w, r, "/admin/external-endpoints", http.StatusFound)
}

func (h *Handlers) ExternalDelete(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	group, name := r.FormValue("group"), r.FormValue("name")
	doc := &configio.ExternalEndpointsFileDoc{}
	if err := configio.Load(h.path(ExternalEndpointsFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	idx := slices.IndexFunc(doc.ExternalEndpoints, func(e configio.ExternalEndpoint) bool {
		return e.Group == group && e.Name == name
	})
	if idx < 0 {
		http.NotFound(w, r)
		return
	}
	doc.ExternalEndpoints = slices.Delete(doc.ExternalEndpoints, idx, idx+1)
	if err := configio.Save(h.path(ExternalEndpointsFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "external endpoint deleted: "+endpointLabel(group, name))
	http.Redirect(w, r, "/admin/external-endpoints", http.StatusFound)
}
