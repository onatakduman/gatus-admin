package handlers

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"

	"golang.org/x/crypto/bcrypt"

	"github.com/onatakduman/gatus-admin/internal/auth"
)

func (h *Handlers) LoginGet(w http.ResponseWriter, r *http.Request) {
	if h.Store.IsAuthed(r) {
		http.Redirect(w, r, "/admin", http.StatusFound)
		return
	}
	h.render(w, r, "login.html", nil)
}

func (h *Handlers) LoginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	client := auth.ClientKey(r)
	if wait, ok := h.LoginLimiter.Reserve(client); !ok {
		log.Printf("login refused for %s: too many failed attempts", client)
		minutes := int(math.Ceil(wait.Minutes()))
		w.Header().Set("Retry-After", strconv.Itoa(minutes*60))
		h.flashErr(r, w, fmt.Sprintf("too many failed attempts, try again in %d min", minutes))
		h.renderStatus(w, r, http.StatusTooManyRequests, "login.html", nil)
		return
	}
	password := r.FormValue("password")
	if err := bcrypt.CompareHashAndPassword([]byte(h.PasswordHash), []byte(password)); err != nil {
		log.Printf("login failed for %s", client)
		h.flashErr(r, w, "invalid password")
		http.Redirect(w, r, "/admin/login", http.StatusFound)
		return
	}
	h.LoginLimiter.Succeeded(client)
	if err := h.Store.SetAuthed(r, w, true); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusFound)
}

func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	_ = h.Store.SetAuthed(r, w, false)
	http.Redirect(w, r, "/admin/login", http.StatusFound)
}
