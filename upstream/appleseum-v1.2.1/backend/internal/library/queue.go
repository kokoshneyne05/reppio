package library

import (
	"context"
	"slices"
	"strconv"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

// Queue adds the selected apps to the session's download queue.
// Already-downloaded apps remain selectable so users can download other versions.
func (s *Service) Queue(ctx context.Context, scope db.Scope, sessionId string, request wire.DownloadRequest) error {
	input := request.Selection
	all := input.Filter != nil
	apps, err := s.db.CatalogSelection(ctx, scope, input)
	if err != nil {
		return err
	}
	if len(apps) == 0 || !all && len(apps) != len(input.Ids) {
		return fault.NotFound
	}
	versions := make(map[int64]string, len(request.Versions))
	for _, choice := range request.Versions {
		appId, _ := strconv.ParseInt(choice.AppId, 10, 64)
		if !slices.Contains(apps, appId) || versions[appId] != "" {
			return fault.InvalidRequest
		}
		available, err := s.db.VersionAvailable(ctx, scope.Owner, appId, choice.VersionId)
		if err != nil {
			return err
		}
		if !available {
			return fault.InvalidRequest
		}
		versions[appId] = choice.VersionId
	}
	return s.db.EnqueueDownloads(ctx, scope, sessionId, apps, versions)
}

// CanRetry reports whether entry can be retried by scope.
func CanRetry(entry db.LibraryEntry, scope db.Scope, canManage, canRetryAppStore bool) bool {
	if entry.Status != wire.Failed {
		return false
	}
	switch entry.Source {
	case wire.PackageSourceStore:
		return canManage
	case wire.PackageSourceAppStore:
		return canRetryAppStore && entry.Owner == scope.Owner
	default:
		return false
	}
}

// Retry requeues failed App Store and store downloads from the caller's selection.
func (s *Service) Retry(ctx context.Context, scope db.Scope, sessionId string, canRetryAppStore, sessionKeyReady bool, input wire.Selection) (appCount, storeCount int, err error) {
	if err := input.For(wire.LibraryTable); err != nil {
		return 0, 0, err
	}
	all := input.Filter != nil
	entries, err := s.db.LibrarySelection(ctx, scope, input, !all)
	if err != nil {
		return 0, 0, err
	}
	var ids []string
	for _, entry := range entries {
		canManage := scope.Owns(entry.Owner)
		if !canManage {
			if !all {
				return 0, 0, fault.ReadOnly
			}
			continue
		}
		if !CanRetry(entry, scope, true, canRetryAppStore) {
			continue
		}
		if entry.Source == wire.PackageSourceAppStore && !sessionKeyReady {
			return 0, 0, fault.SessionKeyRequired
		}
		ids = append(ids, entry.Id)
	}
	if len(ids) == 0 {
		if all {
			return 0, 0, nil
		}
		return 0, 0, fault.ActionUnavailable
	}
	appCount, storeCount, err = s.db.RequeueFailedDownloads(ctx, scope, sessionId, canRetryAppStore, ids)
	if err != nil {
		return 0, 0, err
	}
	if appCount+storeCount == 0 && !all {
		return 0, 0, fault.ActionUnavailable
	}
	return appCount, storeCount, nil
}
