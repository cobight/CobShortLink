package httpapi

import (
	"net/http"

	"github.com/cobight/CobShortLink/internal/domain"
)

func (a *API) listDomains(w http.ResponseWriter, r *http.Request) {
	items, err := a.Domains.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) createDomain(w http.ResponseWriter, r *http.Request) {
	var in domain.DomainInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	actor := currentUser(r)
	d, err := a.Domains.Create(r.Context(), in, actor.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"domain": d})
}

func (a *API) updateDomain(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var in domain.DomainInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	d, err := a.Domains.Update(r.Context(), id, in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"domain": d})
}

func (a *API) deleteDomain(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Domains.Delete(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) setDefaultDomain(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Domains.SetDefault(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
