package api

import (
	"archive/zip"
	"cmp"
	"context"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/artwork"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/storeclient"
	"appleseum/backend/internal/wire"
)

const (
	exportArchiveName = "appleseum-apps.zip"
	yearSeconds       = "31536000"
)

func (a *Server) catalog(r *http.Request, v visit) (wire.CatalogPage, error) {
	query, err := a.listQuery(r.URL.Query(), wire.CatalogTable)
	if err != nil {
		return wire.CatalogPage{}, err
	}
	page, err := a.db.Catalog(r.Context(), v.actor.Scope(), query)
	for i := range page.Items {
		page.Items[i].Icon = a.iconUrl(page.Items[i].Icon)
	}
	return page, err
}

func (a *Server) refreshCatalog(_ *http.Request, v visit) (none, error) {
	return none{}, v.space.RefreshCatalog()
}

func (a *Server) clearCatalog(r *http.Request, v visit) (none, error) {
	return none{}, v.space.ClearCatalog(r.Context())
}

func (a *Server) libraryPage(r *http.Request, v visit) (wire.LibraryPage, error) {
	query, err := a.listQuery(r.URL.Query(), wire.LibraryTable)
	if err != nil {
		return wire.LibraryPage{}, err
	}
	a.ensureStoreProjections(r.Context())
	scope := v.actor.Scope()
	canRetryAppStore := v.actor.SignedIn && !v.actor.Service
	page, err := a.db.Library(r.Context(), scope, query)
	for i := range page.Items {
		item := &page.Items[i]
		item.Tags = []wire.StoreTag{}
		item.Icon = a.iconUrl(item.Icon)
		item.CanRetry = library.CanRetry(db.LibraryEntry{
			Status: item.Status,
			Source: item.Source,
			Owner:  scope.Owner,
		}, scope, item.CanManage, canRetryAppStore)
		if item.ProductId != "" {
			item.Icon = ""
		}
		if meta, ok := a.resolveStoreBundle(r.Context(), item.Source, item.SourceStore, item.Bundle); ok {
			item.Tags = meta.Tags
			applyStoreProductIdentity(&item.ProductId, &item.Name, &item.Icon, item.Icon, meta)
		}
	}
	return page, err
}

func (a *Server) ensureStoreProjections(ctx context.Context) {
	if a.store != nil {
		a.store.EnsureProjections(ctx)
	}
}

func (a *Server) resolveStoreBundle(ctx context.Context, source wire.PackageSource, sourceStore, bundle string) (storeclient.BundleMetadata, bool) {
	if a.store == nil || source != wire.PackageSourceStore || bundle == "" {
		return storeclient.BundleMetadata{}, false
	}
	meta, ok := a.store.ResolveBundle(ctx, sourceStore, bundle)
	if !ok {
		return meta, false
	}
	meta.ProductIcon = a.prefixed(meta.ProductIcon)
	meta.BundleIcon = a.prefixed(meta.BundleIcon)
	return meta, true
}

func applyStoreProductIdentity(productId, name, icon *string, currentIcon string, meta storeclient.BundleMetadata) {
	if meta.ProductId != "" {
		*productId = meta.ProductId
		*name = meta.ProductName
		*icon = meta.ProductIcon
	} else if currentIcon == "" && meta.BundleIcon != "" {
		*icon = meta.BundleIcon
	}
}

func (a *Server) enrichPackageDetails(ctx context.Context, details *wire.PackageDetails) {
	details.Categories = []wire.StoreCategory{}
	details.Tags = []wire.StoreTag{}
	details.BundleTags = nil
	details.Description = nil
	if meta, ok := a.resolveStoreBundle(ctx, details.Source, details.SourceStore, details.Bundle); ok {
		details.Country = meta.Country
		details.Categories = meta.Categories
		details.Tags = meta.Tags
		if len(meta.BundleTags) > 0 {
			details.BundleTags = meta.BundleTags
		}
		if len(meta.BundleDescription) > 0 {
			details.Description = meta.BundleDescription
		}
		if meta.ProductId != "" {
			details.ProductId = meta.ProductId
			details.ProductName = meta.ProductName
			details.ProductIcon = meta.ProductIcon
		}
	}
	for i := range details.Versions {
		v := &details.Versions[i]
		v.Icon = a.iconUrl(v.Icon)
		if v.Icon == "" {
			if meta, ok := a.resolveStoreBundle(ctx, v.Source, v.SourceStore, v.Bundle); ok && meta.BundleIcon != "" {
				v.Icon = meta.BundleIcon
			}
		}
	}
}

func (a *Server) withPackageDetails(
	r *http.Request,
	v visit,
	fn func(context.Context, db.Scope, bool, string, library.DetailsAuth) (wire.PackageDetails, error),
) (wire.PackageDetails, error) {
	id := r.PathValue("id")
	if !wire.Uuid(id) {
		return wire.PackageDetails{}, fault.NotFound
	}
	a.ensureStoreProjections(r.Context())
	mine := r.URL.Query().Get("mine") == "true"
	auth, err := v.space.DrmDetailsAuth(r.Context())
	if err != nil {
		return wire.PackageDetails{}, err
	}
	details, err := fn(r.Context(), v.actor.Scope(), mine, id, auth)
	if err != nil {
		return wire.PackageDetails{}, err
	}
	a.enrichPackageDetails(r.Context(), &details)
	return details, nil
}

func (a *Server) packageDetails(r *http.Request, v visit) (wire.PackageDetails, error) {
	return a.withPackageDetails(r, v, a.library.Details)
}

func (a *Server) unbindPackage(r *http.Request, v visit) (wire.PackageDetails, error) {
	return a.withPackageDetails(r, v, a.library.Unbind)
}

func (a *Server) renamePackage(r *http.Request, v visit, input wire.RenamePackageRequest) (wire.PackageDetails, error) {
	return a.withPackageDetails(r, v, func(ctx context.Context, scope db.Scope, mine bool, id string, auth library.DetailsAuth) (wire.PackageDetails, error) {
		return a.library.Rename(ctx, scope, mine, id, input.Name, auth)
	})
}

func (a *Server) libraryVersions(r *http.Request, v visit, input wire.LibraryVersionsRequest) (wire.LibraryVersionsResult, error) {
	a.ensureStoreProjections(r.Context())
	groups, err := a.db.LibraryVersionGroups(r.Context(), v.actor.Scope(), input.Mine, input.Ids)
	if err != nil {
		return wire.LibraryVersionsResult{}, err
	}
	for i := range groups {
		g := &groups[i]
		g.Icon = a.iconUrl(g.Icon)
		if g.ProductId != "" {
			g.Icon = ""
		}
		productResolved := false
		for j := range g.Versions {
			ver := &g.Versions[j]
			ver.Icon = a.iconUrl(ver.Icon)
			if meta, ok := a.resolveStoreBundle(r.Context(), ver.Source, ver.SourceStore, ver.Bundle); ok {
				if ver.Icon == "" && meta.BundleIcon != "" {
					ver.Icon = meta.BundleIcon
				}
				if !productResolved && meta.ProductId != "" {
					productResolved = true
					g.ProductId = meta.ProductId
					g.Name = meta.ProductName
					g.Icon = meta.ProductIcon
				}
			}
		}
		if g.ProductId == "" && g.Icon == "" && len(g.Versions) > 0 {
			g.Icon = g.Versions[0].Icon
		}
	}
	return wire.LibraryVersionsResult{Groups: groups}, nil
}

// catalogSelection resolves "select all" and re-checks selected apps.
func (a *Server) catalogSelection(r *http.Request, v visit, input wire.Selection) (wire.SelectionResult, error) {
	if err := input.For(wire.CatalogTable); err != nil {
		return wire.SelectionResult{}, err
	}
	apps, err := a.db.CatalogSelection(r.Context(), v.actor.Scope(), input)
	result := wire.SelectionResult{Ids: make([]string, len(apps))}
	for i, app := range apps {
		result.Ids[i] = strconv.FormatInt(app, 10)
	}
	return result, err
}

// librarySelection resolves "select all" and re-checks selected grouped rows:
// which are ready, manageable, retryable, or represent multiple downloaded versions.
func (a *Server) librarySelection(r *http.Request, v visit, input wire.Selection) (wire.LibrarySelectionResult, error) {
	if err := input.For(wire.LibraryTable); err != nil {
		return wire.LibrarySelectionResult{}, err
	}
	if a.store != nil {
		a.store.EnsureProjections(r.Context())
	}
	scope := v.actor.Scope()
	canRetryAppStore := v.actor.SignedIn && !v.actor.Service
	entries, err := a.db.LibraryGroupedSelection(r.Context(), scope, input, true)
	if fault.Is(err, fault.NotFound) {
		// A selected file that is gone invalidates the selection, not the request.
		err = fault.InvalidSelection
	}
	result := wire.LibrarySelectionResult{
		Ids:             []string{},
		ReadyIds:        []string{},
		ManageIds:       []string{},
		RetryIds:        []string{},
		MultiVersionIds: []string{},
	}
	for _, entry := range entries {
		result.Ids = append(result.Ids, entry.Id)
		if entry.Status == wire.Done {
			result.ReadyIds = append(result.ReadyIds, entry.Id)
			if entry.VersionCount > 1 {
				result.MultiVersionIds = append(result.MultiVersionIds, entry.Id)
			}
		}
		if entry.CanManage {
			result.ManageIds = append(result.ManageIds, entry.Id)
		}
		if library.CanRetry(entry.LibraryEntry, scope, entry.CanManage, canRetryAppStore) {
			result.RetryIds = append(result.RetryIds, entry.Id)
		}
	}
	return result, err
}

func (a *Server) queueDownloads(r *http.Request, v visit, input wire.DownloadRequest) (none, error) {
	return none{}, v.space.Queue(r.Context(), input)
}

func (a *Server) retryDownloads(r *http.Request, v visit, input wire.Selection) (none, error) {
	if a.store != nil {
		a.store.EnsureProjections(r.Context())
	}
	canRetryAppStore := v.actor.SignedIn && !v.actor.Service
	sessionKeyReady := !a.cfg.Public || v.space.Unlocked()
	appCount, storeCount, err := a.library.Retry(r.Context(), v.actor.Scope(), v.space.Id, canRetryAppStore, sessionKeyReady, input)
	if err != nil {
		return none{}, err
	}
	if appCount > 0 {
		v.space.WakeDownloads()
	}
	if storeCount > 0 && a.store != nil {
		a.store.Wake()
	}
	return none{}, nil
}

func (a *Server) cancelDownload(r *http.Request, v visit) (none, error) {
	id := r.PathValue("id")
	if !wire.Uuid(id) {
		return none{}, fault.NotFound
	}
	return none{}, a.library.Cancel(r.Context(), v.actor.Scope(), id)
}

func (a *Server) deleteFiles(r *http.Request, v visit, input wire.LibraryDeleteRequest) (none, error) {
	sel := input.Selection()
	if err := sel.For(wire.LibraryTable); err != nil {
		return none{}, err
	}
	if a.store != nil {
		a.store.EnsureProjections(r.Context())
	}
	return none{}, a.library.Delete(r.Context(), v.actor.Scope(), v.actor.ShareScope(), sel, input.StopShares)
}

func (a *Server) resolveDrmTarget(r *http.Request, v visit, targetDsid string) func() (ipa.TargetKey, error) {
	return func() (ipa.TargetKey, error) {
		if v.actor.Service {
			return ipa.TargetKey{}, fault.DrmKeyMissing
		}
		return v.space.ResolveTargetDrmKey(r.Context(), targetDsid)
	}
}

func (a *Server) prepareExport(r *http.Request, v visit, input wire.ExportRequest) (wire.FileExport, error) {
	if a.store != nil {
		a.store.EnsureProjections(r.Context())
	}
	id, err := a.library.Prepare(r.Context(), &v.space.Exports, v.actor.Scope(), input, a.resolveDrmTarget(r, v, input.TargetDsid))
	return wire.FileExport{Url: a.prefixed("/api/library/exports/" + id)}, err
}

// downloadExport sends one IPA (directly or via zero-copy overlay), or several as an uncompressed archive.
func (a *Server) downloadExport(w http.ResponseWriter, r *http.Request, v visit) error {
	a.ensureStoreProjections(r.Context())
	files, release, err := a.library.Open(r.Context(), &v.space.Exports, v.actor.Scope(), r.PathValue("id"))
	if err != nil {
		return err
	}
	defer release()
	w.Header().Set("Cache-Control", "no-store")
	attachment := func(name string) string {
		return mime.FormatMediaType("attachment", map[string]string{"filename": name})
	}
	if len(files) == 1 {
		content, modTime, _, err := openServedIpa(files[0].Path, files[0].Sinfs)
		if err != nil {
			if os.IsNotExist(err) {
				return fault.MissingPackage
			}
			return err
		}
		defer content.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", attachment(files[0].Name))
		http.ServeContent(w, r, files[0].Name, modTime, content)
		return nil
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", attachment(exportArchiveName))
	if r.Method == http.MethodHead {
		return nil
	}
	archive := zip.NewWriter(w)
	for _, item := range files {
		// The response has started, so a failure can only end it early.
		if err := addToArchive(archive, item.Path, item); err != nil || r.Context().Err() != nil {
			a.debug.ExportError(w, r, "file_export", err)
			return nil
		}
	}
	if err := archive.Close(); err != nil {
		a.debug.ExportError(w, r, "file_export", err)
	}
	return nil
}

func addToArchive(archive *zip.Writer, path string, item library.ExportFile) error {
	content, modTime, _, err := openServedIpa(path, item.Sinfs)
	if err != nil {
		return err
	}
	defer content.Close()
	header := &zip.FileHeader{Name: item.Name, Method: zip.Store}
	header.SetModTime(modTime)
	entry, err := archive.CreateHeader(header)
	if err == nil {
		_, err = io.Copy(entry, content)
	}
	return err
}

func (a *Server) icon(w http.ResponseWriter, r *http.Request, v visit) error {
	name := r.PathValue("name")
	if !artwork.ValidName(name) {
		return fault.NotFound
	}
	if visible, err := a.db.CanReadIcon(r.Context(), v.actor.Scope(), name); err != nil || !visible {
		return cmp.Or(err, error(fault.NotFound))
	}
	file, err := os.Open(a.db.IconPath(name))
	if err != nil {
		return fault.NotFound
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age="+yearSeconds+", immutable")
	http.ServeContent(w, r, name, stat.ModTime(), file)
	return nil
}
