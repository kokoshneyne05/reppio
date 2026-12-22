package library

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

const (
	maxExportTickets = 16
	exportLifetime   = time.Hour
)

type ExportFile struct {
	Id, Name, Path string
	Info           os.FileInfo
	Sinfs          map[string][]byte
}

type ticket struct {
	owner   string
	mode    wire.ExportMode
	ids     []string
	sinfs   map[string]map[string][]byte
	expires time.Time
}

// Exports are a browser session's download links: a link names files chosen
// earlier, so the browser can fetch them with a plain GET.
type Exports struct {
	mu      sync.Mutex
	tickets map[string]ticket
}

func (s *Service) readyRecords(ctx context.Context, scope db.Scope, input wire.Selection) ([]db.LibraryEntry, []db.ExportRecord, error) {
	entries, err := s.db.SelectReadyEntries(ctx, scope, input)
	if err != nil {
		return nil, nil, err
	}
	if len(entries) == 0 {
		return nil, nil, fault.InvalidSelection
	}
	ids := make([]string, len(entries))
	for i, entry := range entries {
		if entry.Status != wire.Done {
			return nil, nil, fault.ActionUnavailable
		}
		ids[i] = entry.Id
	}
	records, err := s.db.ExportRecords(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	if len(records) != len(entries) {
		return nil, nil, fault.NotFound
	}
	return entries, records, nil
}

func (s *Service) exportFiles(ctx context.Context, scope db.Scope, input wire.Selection) ([]ExportFile, error) {
	_, records, err := s.readyRecords(ctx, scope, input)
	if err != nil {
		return nil, err
	}
	files := make([]ExportFile, len(records))
	names := map[string]bool{}
	for i, record := range records {
		name := ExportFilename(record.Name, record.ProductName, record.CustomName, record.Version, record.AppId)
		if names[name] {
			name = strings.TrimSuffix(name, ".ipa") + "_" + record.Id + ".ipa"
		}
		names[name] = true
		path := s.db.PackageFilePath(record.Id, record.BlobSha256)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fault.MissingPackage
		}
		files[i] = ExportFile{Id: record.Id, Name: name, Path: path, Info: info}
	}
	return files, nil
}

// Prepare checks the selection and returns a link id for it.
func (s *Service) Prepare(ctx context.Context, exports *Exports, scope db.Scope, input wire.ExportRequest, resolveTarget func() (ipa.TargetKey, error)) (string, error) {
	files, err := s.exportFiles(ctx, scope, input.Selection())
	if err != nil {
		return "", err
	}
	ids := make([]string, len(files))
	for i, file := range files {
		ids[i] = file.Id
	}
	if err := s.ensureNormalizedIds(ctx, ids); err != nil {
		return "", err
	}

	var ticketSinfs map[string]map[string][]byte
	if input.Mode == wire.ExportAccount {
		var target ipa.TargetKey
		targetResolved := false
		defer target.Clear()
		s.files.RLock()
		files, err = s.exportFiles(ctx, scope, wire.Selection{Ids: ids})
		if err != nil {
			s.files.RUnlock()
			return "", err
		}
		for _, file := range files {
			synthesized, hasManifest, synthErr := ipa.ReadAndSynthesizePortableSinfs(file.Path, &target, &targetResolved, resolveTarget)
			if synthErr != nil {
				s.files.RUnlock()
				if errors.Is(synthErr, ipa.ErrInvalidPortableManifest) {
					return "", fault.InvalidIpa
				}
				return "", synthErr
			}
			if !hasManifest {
				continue
			}
			if ticketSinfs == nil {
				ticketSinfs = make(map[string]map[string][]byte)
			}
			ticketSinfs[file.Id] = synthesized
		}
		s.files.RUnlock()
	}

	now := time.Now()
	exports.mu.Lock()
	defer exports.mu.Unlock()
	if exports.tickets == nil {
		exports.tickets = make(map[string]ticket)
	}
	oldest := ""
	for id, t := range exports.tickets {
		if !now.Before(t.expires) {
			delete(exports.tickets, id)
		} else if oldest == "" || t.expires.Before(exports.tickets[oldest].expires) {
			oldest = id
		}
	}
	if len(exports.tickets) >= maxExportTickets {
		delete(exports.tickets, oldest)
	}
	id := db.NewId()
	exports.tickets[id] = ticket{owner: scope.Owner, mode: input.Mode, ids: ids, sinfs: ticketSinfs, expires: now.Add(exportLifetime)}
	return id, nil
}

// Open resolves a link to its files again. The files stay in place until release.
func (s *Service) Open(ctx context.Context, exports *Exports, scope db.Scope, id string) (files []ExportFile, release func(), err error) {
	exports.mu.Lock()
	t, ok := exports.tickets[id]
	exports.mu.Unlock()
	if !ok || scope.Public && scope.Owner != t.owner || !time.Now().Before(t.expires) {
		return nil, nil, fault.NotFound
	}
	s.files.RLock()
	if files, err = s.exportFiles(ctx, scope, wire.Selection{Ids: t.ids}); err != nil {
		s.files.RUnlock()
		return nil, nil, err
	}
	for i := range files {
		files[i].Sinfs = t.sinfs[files[i].Id]
		if t.mode == wire.ExportAccount && len(files[i].Sinfs) == 0 {
			manifest, readErr := ipa.ReadPortableManifest(files[i].Path)
			if readErr == nil {
				manifest.Clear()
				s.files.RUnlock()
				return nil, nil, fault.NotFound
			}
			if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, zip.ErrFormat) {
				s.files.RUnlock()
				if errors.Is(readErr, ipa.ErrInvalidPortableManifest) {
					return nil, nil, fault.InvalidIpa
				}
				return nil, nil, readErr
			}
		}
	}
	return files, s.files.RUnlock, nil
}
