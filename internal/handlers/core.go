package handlers

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

func (h *Handlers) CoreGet(w http.ResponseWriter, r *http.Request) {
	doc := &configio.CoreFileDoc{}
	if err := configio.LoadPlain(h.path(configio.CoreFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, r, "core.html", map[string]any{
		"Core":         doc,
		"StorageTypes": storageTypesFor(keep(doc.Storage).Type),
	})
}

// storageTypesFor adds the type from the file when it is not one Gatus has, such
// as an environment variable, so that saving does not reset it.
func storageTypesFor(current string) []string {
	types := []string{"memory", "sqlite", "postgres"}
	if current == "" || slices.Contains(types, current) {
		return types
	}
	return append([]string{current}, types...)
}

func (h *Handlers) CorePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Everything the form does not show stays as it is.
	doc := &configio.CoreFileDoc{}
	if err := configio.LoadPlain(h.path(configio.CoreFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	web := keep(doc.Web)
	web.Address = formStr(r, "web_address")
	web.Port, _ = strconv.Atoi(formStr(r, "web_port"))
	doc.Web = web
	if web.Address == "" && web.Port == 0 && len(web.Extra) == 0 {
		doc.Web = nil
	}

	storage := keep(doc.Storage)
	storage.Type = formStr(r, "storage_type")
	storage.Path = formStr(r, "storage_path")
	doc.Storage = storage
	if storage.Type == "" && storage.Path == "" && len(storage.Extra) == 0 {
		doc.Storage = nil
	}

	if metrics := r.FormValue("metrics") == "on"; metrics || doc.Metrics != nil {
		doc.Metrics = &metrics
	}

	conc, _ := strconv.Atoi(formStr(r, "concurrency"))
	doc.Concurrency = conc

	if err := configio.Save(h.path(configio.CoreFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "core saved")
	http.Redirect(w, r, "/admin/core", http.StatusFound)
}
