package handlers

import (
	"net/http"
	"strings"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

func (h *Handlers) MaintenanceGet(w http.ResponseWriter, r *http.Request) {
	doc, converted, dropped, err := configio.LoadMaintenance(h.path(configio.MaintenanceFile))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, r, "maintenance.html", map[string]any{
		"M": doc.Maintenance, "WeekDays": configio.WeekDays,
		"Converted": converted, "Dropped": dropped,
	})
}

func (h *Handlers) MaintenancePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	doc, converted, dropped, err := configio.LoadMaintenance(h.path(configio.MaintenanceFile))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	m := doc.Maintenance
	m.Start = formStr(r, "start")
	m.Duration = formStr(r, "duration")
	m.Timezone = formStr(r, "timezone")
	m.Every = r.Form["every"]
	if r.FormValue("enabled") != "on" {
		off := false
		m.Enabled = &off
	} else if m.Enabled != nil {
		*m.Enabled = true
	}

	if m.Start == "" && m.Duration == "" {
		// Without a window the section has to go: Gatus takes a maintenance
		// section with no start for a mistake and does not start.
		doc.Maintenance = nil
	} else if err := m.Validate(); err != nil {
		h.renderStatus(w, r, http.StatusBadRequest, "maintenance.html", map[string]any{
			"M": m, "WeekDays": configio.WeekDays,
			"Converted": converted, "Dropped": dropped, "Error": err.Error(),
		})
		return
	}
	if err := configio.Save(h.path(configio.MaintenanceFile), doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.flashOk(r, w, "maintenance saved")
	http.Redirect(w, r, "/admin/maintenance", http.StatusFound)
}

func trimAt(vs []string, i int) string {
	if i >= len(vs) {
		return ""
	}
	return strings.TrimSpace(vs[i])
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
