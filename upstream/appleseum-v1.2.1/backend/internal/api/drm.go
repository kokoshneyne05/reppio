package api

import (
	"net/http"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

func (a *Server) drmKeys(r *http.Request, v visit) (wire.DrmKeyList, error) {
	if v.actor.Service {
		return wire.DrmKeyList{}, fault.NotFound
	}
	return v.space.ListDrmKeys(r.Context())
}

func (a *Server) retryDrmKey(r *http.Request, v visit) (none, error) {
	if v.actor.Service {
		return none{}, fault.NotFound
	}
	return none{}, v.space.RetryDrmKey(r.Context())
}

func (a *Server) importDrmKey(r *http.Request, v visit, input wire.DrmKeyImportRequest) (wire.DrmKeySummary, error) {
	if v.actor.Service {
		return wire.DrmKeySummary{}, fault.NotFound
	}
	return v.space.ImportDrmKey(r.Context(), input)
}

func (a *Server) exportDrmKey(r *http.Request, v visit) (wire.DrmKeyExport, error) {
	if v.actor.Service {
		return wire.DrmKeyExport{}, fault.NotFound
	}
	dsid := r.PathValue("dsid")
	if !wire.Number(dsid) {
		return wire.DrmKeyExport{}, fault.NotFound
	}
	return v.space.ExportDrmKey(r.Context(), dsid)
}

func (a *Server) deleteDrmKey(r *http.Request, v visit) (none, error) {
	if v.actor.Service {
		return none{}, fault.NotFound
	}
	dsid := r.PathValue("dsid")
	if !wire.Number(dsid) {
		return none{}, fault.NotFound
	}
	return none{}, v.space.DeleteDrmKey(r.Context(), dsid)
}

func (a *Server) oneTimeDrmLogin(r *http.Request, v visit, input wire.OneTimeDrmLoginRequest) (wire.DrmKeySummary, error) {
	if v.actor.Service {
		return wire.DrmKeySummary{}, fault.NotFound
	}
	return v.space.OneTimeDrmLogin(r.Context(), input)
}
