package api

import (
	"net/http"

	"appleseum/backend/internal/wire"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/session"
)

const (
	// anyone: also a browser that has not signed in.
	anyone access = iota
	// reader: whoever may see the library — anyone locally, an account or the service publicly.
	reader
	// hiddenReader is reader, but a stranger learns nothing: the answer is not_found.
	hiddenReader
	// owner: a signed-in Apple account.
	owner
	// administrator: device settings; the service account has no device, so for it they do not exist.
	administrator
	// debugging: the journal, when the server runs with it.
	debugging
	// operator: anyone locally, or only the service account in public mode.
	operator
)

const (
	noKey keyUse = iota
	// keyOffered: sign-in creates the session the key will protect.
	keyOffered
	// keyRequired: the route calls Apple with the saved session.
	keyRequired
)

// access is what a route requires of whoever calls it.
type access int

func (a access) allows(actor session.Actor) error {
	switch {
	case a == reader && !actor.Library(), a == owner && !actor.SignedIn:
		return fault.SignInRequired
	case a == hiddenReader && !actor.Library(), a == administrator && actor.Service, a == operator && actor.Public && !actor.Service:
		return fault.NotFound
	}
	return nil
}

// keyUse is how a route relates to the browser's key of the saved Apple session.
type keyUse int

type route struct {
	pattern string
	class   RateClass
	access  access
	key     keyUse
	endpoint
}

func (a *Server) table() []route {
	routes := []route{
		{"GET /api/health", Read, anyone, noKey, out(http.StatusOK, a.health)},
		{"GET /api/state", Read, anyone, noKey, out(http.StatusOK, a.state)},
		{"GET /api/update", Read, operator, noKey, out(http.StatusOK, a.updateStatus)},
		{"PUT /api/preferences", Action, anyone, noKey, in(http.StatusOK, a.savePreferences)},
		{"PUT /api/table-settings/catalog", Action, anyone, noKey, in(http.StatusOK, a.saveCatalogView)},
		{"PUT /api/table-settings/store", Action, anyone, noKey, in(http.StatusOK, a.saveStoreView)},
		{"PUT /api/table-settings/library", Action, anyone, noKey, in(http.StatusOK, a.saveLibraryView)},
		{"PUT /api/table-settings/shares", Action, anyone, noKey, in(http.StatusOK, a.saveShareView)},
		{"POST /api/login", LoginPeer, anyone, keyOffered, raw(a.login, wire.LoginRequest{}, wire.Account{}, wire.ServiceLogin{})},
		{"POST /api/logout", Action, anyone, noKey, raw(a.logout, nil)},

		{"GET /api/profile", Read, owner, noKey, out(http.StatusOK, a.profile)},

		{"GET /api/catalog", Read, owner, noKey, out(http.StatusOK, a.catalog)},
		{"POST /api/catalog/refresh", Action, owner, keyRequired, out(http.StatusAccepted, a.refreshCatalog)},
		{"DELETE /api/catalog", Action, owner, noKey, out(http.StatusNoContent, a.clearCatalog)},
		{"POST /api/catalog/{id}/versions", Action, owner, keyRequired, raw(a.versions, wire.VersionPageRequest{}, wire.VersionPage{}, wire.VersionLoadEvent{})},
		{"POST /api/catalog/selection", Read, owner, noKey, in(http.StatusOK, a.catalogSelection)},
		{"POST /api/downloads", Action, owner, keyRequired, in(http.StatusAccepted, a.queueDownloads)},
		{"POST /api/downloads/retry", Action, reader, keyOffered, in(http.StatusAccepted, a.retryDownloads)},
		{"POST /api/downloads/{id}/cancel", Action, reader, noKey, out(http.StatusAccepted, a.cancelDownload)},

		{"GET /api/store/stores", Read, reader, noKey, out(http.StatusOK, a.storeSources)},
		{"GET /api/store/catalog", Read, reader, noKey, out(http.StatusOK, a.storeCatalog)},
		{"POST /api/store/selection", Read, reader, noKey, in(http.StatusOK, a.storeSelection)},
		{"POST /api/store/refresh", Action, reader, noKey, in(http.StatusOK, a.storeRefresh)},
		{"POST /api/store/versions", Read, reader, noKey, in(http.StatusOK, a.storeVersions)},
		{"POST /api/store/downloads", Action, reader, noKey, in(http.StatusAccepted, a.storeDownloads)},
		{"GET /api/store/icons/{owner}/{repo}/{name}", Read, hiddenReader, noKey, raw(a.storeIcon, nil)},

		{"GET /api/library", Read, reader, noKey, out(http.StatusOK, a.libraryPage)},
		{"GET /api/library/details/{id}", Read, reader, keyOffered, out(http.StatusOK, a.packageDetails)},
		{"PUT /api/library/details/{id}/name", Action, reader, keyOffered, in(http.StatusOK, a.renamePackage)},
		{"POST /api/library/unbind/{id}", Action, reader, keyOffered, out(http.StatusOK, a.unbindPackage)},
		{"POST /api/library/versions", Read, reader, noKey, in(http.StatusOK, a.libraryVersions)},
		{"GET /api/drm-keys", Read, reader, noKey, out(http.StatusOK, a.drmKeys)},
		{"POST /api/drm-keys/retry", Action, owner, keyRequired, out(http.StatusAccepted, a.retryDrmKey)},
		{"POST /api/drm-keys/import", Action, reader, keyRequired, in(http.StatusOK, a.importDrmKey)},
		{"POST /api/drm-keys/one-time-login", LoginPeer, reader, keyRequired, in(http.StatusOK, a.oneTimeDrmLogin)},
		{"POST /api/drm-keys/{dsid}/export", Action, reader, keyRequired, out(http.StatusOK, a.exportDrmKey)},
		{"DELETE /api/drm-keys/{dsid}", Action, reader, noKey, out(http.StatusNoContent, a.deleteDrmKey)},
		{"POST /api/library/selection", Read, reader, noKey, in(http.StatusOK, a.librarySelection)},
		{"PUT /api/library/imports/{id}", Action, reader, noKey, raw(a.importIpa, nil, wire.Created{})},
		{"POST /api/library/delete", Action, reader, noKey, in(http.StatusNoContent, a.deleteFiles)},
		{"POST /api/library/export", Action, reader, keyOffered, in(http.StatusCreated, a.prepareExport)},
		{"GET /api/library/exports/{id}", Files, hiddenReader, noKey, raw(a.downloadExport, nil)},
		{"GET /api/icons/{name}", Read, hiddenReader, noKey, raw(a.icon, nil)},

		{"GET /api/shares", Read, reader, noKey, out(http.StatusOK, a.sharesPage)},
		{"GET /api/shares/{id}/progress/{trace}", Read, reader, noKey, out(http.StatusOK, a.installationProgress)},
		{"GET /api/shares/{id}", Read, reader, noKey, out(http.StatusOK, a.share)},
		{"POST /api/shares/preflight", Read, reader, keyOffered, in(http.StatusOK, a.preflightShare)},
		{"POST /api/shares", Action, reader, keyOffered, in(http.StatusCreated, a.startShare)},
		{"POST /api/shares/selection", Read, reader, noKey, in(http.StatusOK, a.selectShares)},
		{"POST /api/shares/stop", Action, reader, noKey, in(http.StatusNoContent, a.stopShares)},

		{"GET /api/debug", Debug, debugging, noKey, out(http.StatusOK, a.journal)},
		{"GET /api/debug/info", Debug, debugging, noKey, out(http.StatusOK, a.process)},
		{"DELETE /api/debug", Action, debugging, noKey, out(http.StatusNoContent, a.clearJournal)},
		{"GET /api/debug/selection", Debug, debugging, noKey, out(http.StatusOK, a.selectExchanges)},
		{"GET /api/debug/responses/{id}", Debug, debugging, noKey, raw(a.downloadExchange, nil)},
		{"POST /api/debug/responses", Debug, debugging, noKey, raw(a.exportExchanges, wire.DebugExportRequest{})},
		{"GET /api/debug/csv", Debug, debugging, noKey, raw(a.downloadJournal, nil)},
	}
	if a.cfg.Admin {
		routes = append(routes,
			route{"GET /api/admin/device", Read, administrator, noKey, out(http.StatusOK, a.device)},
			route{"PUT /api/admin/device", Action, administrator, noKey, in(http.StatusOK, a.saveDevice)},
			route{"POST /api/admin/device/reset", Action, administrator, noKey, out(http.StatusOK, a.resetDevice)},
		)
	}
	if a.cfg.StoreAdmin && !a.cfg.Public {
		routes = append(routes,
			route{"GET /api/store-admin/library", Read, reader, noKey, storeAdminOut(a, http.StatusOK, a.storeAdminLibrary)},
			route{"GET /api/store-admin/stores", Read, reader, noKey, storeAdminOut(a, http.StatusOK, a.storeAdminList)},
			route{"POST /api/store-admin/stores", Action, reader, noKey, storeAdminIn(a, http.StatusCreated, a.storeAdminAddStore)},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}", Action, reader, noKey, storeAdminRepoOut(a, http.StatusNoContent, a.storeAdminRemoveStore)},
			route{"GET /api/store-admin/stores/{owner}/{repo}", Read, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminOverview)},
			route{"PUT /api/store-admin/stores/{owner}/{repo}/token", Action, reader, noKey, storeAdminRepoIn(a, http.StatusOK, a.storeAdminSetToken)},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}/token", Action, reader, noKey, storeAdminRepoOut(a, http.StatusNoContent, a.storeAdminDeleteToken)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/token/check", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminCheckToken)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/sync", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminSync)},
			route{"GET /api/store-admin/stores/{owner}/{repo}/icons/{name}", Read, reader, noKey, storeAdminRepoRaw(a, a.storeAdminIcon, nil)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/check/library/{id}", Read, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminCheckLibrary)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/add/library/{id}", Action, reader, noKey, storeAdminRepoRaw(a, a.storeAdminAddLibrary, wire.StoreAddOptions{}, wire.StoreOverview{}, wire.StoreAddEvent{})},
			route{"POST /api/store-admin/stores/{owner}/{repo}/check/upload", Read, reader, noKey, storeAdminRepoRaw(a, a.storeAdminCheckUpload, nil, wire.StoreCheckResult{})},
			route{"POST /api/store-admin/stores/{owner}/{repo}/add/upload", Action, reader, noKey, storeAdminRepoRaw(a, a.storeAdminAddUpload, nil, wire.StoreOverview{}, wire.StoreAddEvent{})},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}/versions/{bundleId}/{cdHash}", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminRemoveVersion)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/icons", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminUploadIcon)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/categories", Action, reader, noKey, storeAdminRepoIn(a, http.StatusOK, a.storeAdminSaveCategory)},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}/categories/{id}", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminDeleteCategory)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/products", Action, reader, noKey, storeAdminRepoIn(a, http.StatusOK, a.storeAdminSaveProduct)},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}/products/{id}", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminDeleteProduct)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/tags", Action, reader, noKey, storeAdminRepoIn(a, http.StatusOK, a.storeAdminSaveTag)},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}/tags/{id}", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminDeleteTag)},
			route{"PUT /api/store-admin/stores/{owner}/{repo}/bundles/{bundleId}", Action, reader, noKey, storeAdminRepoIn(a, http.StatusOK, a.storeAdminUpdateBundle)},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}/bundles/{bundleId}", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminDeleteBundle)},
			route{"GET /api/store-admin/stores/{owner}/{repo}/push", Read, reader, noKey, storeAdminRepoRaw(a, a.storeAdminWatchPush, nil, wire.StoreOverview{}, wire.StoreAddEvent{})},
			route{"DELETE /api/store-admin/stores/{owner}/{repo}/draft", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminDiscardDraft)},
			route{"POST /api/store-admin/stores/{owner}/{repo}/push", Action, reader, noKey, storeAdminRepoRaw(a, a.storeAdminPushDraft, nil, wire.StoreOverview{}, wire.StoreAddEvent{})},
			route{"POST /api/store-admin/stores/{owner}/{repo}/publish", Action, reader, noKey, storeAdminRepoOut(a, http.StatusOK, a.storeAdminPublish)},
		)
	}
	return routes
}
