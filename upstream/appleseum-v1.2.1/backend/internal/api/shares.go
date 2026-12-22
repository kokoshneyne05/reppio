package api

import (
	"cmp"
	"context"
	"net/http"
	"time"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/sharing"
	"appleseum/backend/internal/storeclient"
	"appleseum/backend/internal/wire"
)

// describe completes a share for the interface: its installation link, remote QR target, and icon address.
func (a *Server) describe(r *http.Request, share *wire.Share) {
	manifestPath := a.prefixed(sharing.ManifestPath(share.Id))
	share.Url = a.cfg.Install.InstallUrl(hostingRequest(r), manifestPath)
	if qrUrl, ok := a.cfg.Install.RemoteInstallUrl(hostingRequest(r), manifestPath); ok {
		share.QrUrl = qrUrl
	}
	share.Icon = a.iconUrl(share.Icon)
}

func (a *Server) enrichShares(ctx context.Context, shares ...*wire.Share) error {
	if len(shares) == 0 {
		return nil
	}
	ids := make([]string, len(shares))
	for i, s := range shares {
		s.Items = []wire.ShareItem{}
		ids[i] = s.Id
	}
	pkgMap, err := a.db.SharePackages(ctx, ids)
	if err != nil {
		return err
	}
	for _, s := range shares {
		rows := pkgMap[s.Id]
		items := make([]wire.ShareItem, 0, len(rows))
		for _, row := range rows {
			bundleIcon := a.iconUrl(row.Icon)
			item := wire.ShareItem{
				Id:         row.Id,
				Name:       cmp.Or(row.DisplayName, row.Name),
				Icon:       bundleIcon,
				BundleName: row.Name,
				BundleIcon: bundleIcon,
				Version:    row.Version,
				MinimumOs:  row.MinimumOs,
				ReleasedAt: row.ReleasedAt,
			}
			if meta, ok := a.resolveStoreBundle(ctx, row.Source, row.SourceStore, row.Bundle); ok {
				if meta.BundleIcon != "" && item.BundleIcon == "" {
					item.BundleIcon = meta.BundleIcon
				}
				applyStoreProductIdentity(&item.ProductId, &item.Name, &item.Icon, item.Icon, meta)
			}
			items = append(items, item)
		}
		s.Items = items
		if len(items) > 0 {
			if items[0].ProductId != "" {
				s.Name = items[0].Name
				s.Icon = items[0].Icon
			} else if s.Icon == "" && items[0].Icon != "" {
				s.Icon = items[0].Icon
			}
		}
	}
	return nil
}

func (a *Server) preflightShare(r *http.Request, v visit, input wire.Selection) (wire.SharePreflight, error) {
	if err := input.For(wire.LibraryTable); err != nil {
		return wire.SharePreflight{}, err
	}
	a.ensureStoreProjections(r.Context())
	var keys []wire.DrmKeySummary
	if !v.actor.Service {
		list, err := v.space.ListDrmKeys(r.Context())
		if err != nil {
			return wire.SharePreflight{}, err
		}
		keys = list.Items
	}
	userHex := v.space.CurrentAccountUserHex(r.Context())
	auth, err := v.space.DrmDetailsAuth(r.Context())
	if err != nil {
		return wire.SharePreflight{}, err
	}
	res, err := a.library.Preflight(r.Context(), v.actor.Scope(), input, auth, keys, userHex)
	if err != nil {
		rawlog.Log("share preflight error=%s", rawlog.Error(err))
		return wire.SharePreflight{}, err
	}
	if a.store != nil && len(res.Items) > 0 {
		ids := make([]string, len(res.Items))
		for i, item := range res.Items {
			ids[i] = item.Id
		}
		if recs, recErr := a.db.ExportRecords(r.Context(), ids); recErr == nil {
			type preflightMeta struct {
				bundleName string
				meta       storeclient.BundleMetadata
			}
			recById := make(map[string]preflightMeta, len(recs))
			for _, rec := range recs {
				if meta, ok := a.resolveStoreBundle(r.Context(), rec.Source, rec.SourceStore, rec.Bundle); ok {
					recById[rec.Id] = preflightMeta{bundleName: rec.Name, meta: meta}
				}
			}
			for i := range res.Items {
				item := &res.Items[i]
				if patch, ok := recById[item.Id]; ok {
					item.BundleName = patch.bundleName
					applyStoreProductIdentity(&item.ProductId, &item.Name, &item.Icon, item.Icon, patch.meta)
				}
			}
		}
	}
	for i := range res.Items {
		res.Items[i].Icon = a.prefixed(res.Items[i].Icon)
	}
	var openCount, portableCount, boundCount, missingCount, sigWarnCount int
	for _, item := range res.Items {
		switch item.FairPlay {
		case wire.PreflightOpen:
			openCount++
		case wire.PreflightPortable:
			portableCount++
		case wire.PreflightBound:
			boundCount++
		case wire.PreflightMissingLicense:
			missingCount++
		}
		if item.Signature != wire.PreflightSignatureOk {
			sigWarnCount++
		}
	}
	rawlog.Log("share preflight items=%d open=%d portable=%d bound=%d missing_license=%d sig_warn=%d keys=%d",
		len(res.Items), openCount, portableCount, boundCount, missingCount, sigWarnCount, len(res.Keys))
	return res, nil
}

func (a *Server) startShare(r *http.Request, v visit, input wire.ShareRequest) (wire.Share, error) {
	if v.actor.Service {
		return wire.Share{}, fault.NotFound
	}
	if err := a.verifyManifestHost(r, v); err != nil {
		return wire.Share{}, err
	}
	a.ensureStoreProjections(r.Context())
	if err := a.library.EnsureNormalized(r.Context(), v.actor.Scope(), input.Selection()); err != nil {
		return wire.Share{}, err
	}
	defer a.library.LockFilesRead()()
	share, err := sharing.Start(r.Context(), a.db, v.actor.Scope(), v.actor.ShareOwner(), v.space.Id, input.Selection(), a.resolveDrmTarget(r, v, input.TargetDsid))
	rawlog.Log("share start count=%d target_selected=%t has_target_account=%t error=%s",
		share.Count, input.TargetDsid != "", share.TargetAccount != "", rawlog.Error(err))
	if err == nil {
		a.touchShare(share.Id)
		a.describe(r, &share)
		if enrichErr := a.enrichShares(r.Context(), &share); enrichErr != nil {
			return wire.Share{}, enrichErr
		}
	}
	return share, err
}

// verifyManifestHost checks, when the share is created on the device that
// will install it, that the device can resolve the manifest's host name.
func (a *Server) verifyManifestHost(r *http.Request, v visit) error {
	request := hostingRequest(r)
	if !a.cfg.Install.RequiresManifestHostCheck(request) {
		return nil
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(v.space.Context(), cancel)()
	started := time.Now()
	err := a.cfg.Install.VerifyManifestHost(ctx, request, a.cfg.Lookup)
	event := wire.DebugEvent{Source: "Hosting", Method: "DNS", Target: "manifest_dns", Status: http.StatusOK, DurationMs: time.Since(started).Milliseconds(), Detail: "verified"}
	if err != nil {
		event.Status, event.Detail = http.StatusBadGateway, err.Error()
	}
	rawlog.Log("manifest DNS check duration_ms=%d status=%d detail=%s", event.DurationMs, event.Status, event.Detail)
	a.debug.Event(event)
	if err != nil {
		return fault.DeliveryVerificationFailed
	}
	return nil
}

func (a *Server) sharesPage(r *http.Request, v visit) (wire.SharePage, error) {
	query, err := a.listQuery(r.URL.Query(), wire.SharesTable)
	if err != nil {
		return wire.SharePage{}, err
	}
	a.ensureStoreProjections(r.Context())
	page, err := a.db.Shares(r.Context(), v.actor.ShareScope(), query)
	if err != nil {
		return wire.SharePage{}, err
	}
	ptrs := make([]*wire.Share, len(page.Items))
	for i := range page.Items {
		a.describe(r, &page.Items[i])
		ptrs[i] = &page.Items[i]
	}
	if err := a.enrichShares(r.Context(), ptrs...); err != nil {
		return wire.SharePage{}, err
	}
	return page, nil
}

func (a *Server) share(r *http.Request, v visit) (wire.Share, error) {
	id := r.PathValue("id")
	if !wire.Uuid(id) {
		return wire.Share{}, fault.NotFound
	}
	a.ensureStoreProjections(r.Context())
	share, err := a.db.Share(r.Context(), v.actor.ShareScope(), id)
	if err == nil {
		a.describe(r, &share)
		if enrichErr := a.enrichShares(r.Context(), &share); enrichErr != nil {
			return wire.Share{}, enrichErr
		}
	}
	return share, err
}

// selectShares resolves "select all" of the share list.
func (a *Server) selectShares(r *http.Request, v visit, input wire.Selection) (wire.SelectionResult, error) {
	if err := input.For(wire.SharesTable); err != nil || input.Filter == nil {
		return wire.SelectionResult{}, cmp.Or(err, error(fault.InvalidRequest))
	}
	a.ensureStoreProjections(r.Context())
	ids, err := a.db.SelectShares(r.Context(), v.actor.ShareScope(), input.Filter.Query)
	return wire.SelectionResult{Ids: ids}, err
}

func (a *Server) stopShares(r *http.Request, v visit, input wire.Selection) (none, error) {
	if err := input.For(wire.SharesTable); err != nil {
		return none{}, err
	}
	a.ensureStoreProjections(r.Context())
	if err := a.db.StopShares(r.Context(), v.actor.ShareScope(), input); err != nil {
		return none{}, err
	}
	if input.Filter == nil {
		a.forgetShares(input.Ids...)
	}
	return none{}, nil
}

func (a *Server) installationProgress(r *http.Request, v visit) (wire.InstallationProgress, error) {
	id, trace := r.PathValue("id"), r.PathValue("trace")
	if !wire.Uuid(id) || !sharing.ValidTrace(trace) {
		return wire.InstallationProgress{}, fault.NotFound
	}
	if _, err := a.db.Share(r.Context(), v.actor.ShareScope(), id); err != nil {
		return wire.InstallationProgress{}, err
	}
	return a.progress.Snapshot(id, trace), nil
}
