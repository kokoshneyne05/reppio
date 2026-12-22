// Package storeclient fetches published appleseum-store indexes, caches icons, and downloads store IPAs.
package storeclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/fsutil"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

const (
	defStoreIndexUrl    = "https://github.com/hyperion-cs/appleseum-store/releases/latest/download/index.v2.zip"
	storesCacheDirName  = "stores"
	indexCacheFilename  = "index.v2.yaml"
	metaCacheFilename   = "meta.json"
	iconsCacheDirName   = "icons"
	storeUserAgent      = "Appleseum-StoreClient"
	maxRedirects        = 10
	maxIndexZipBytes    = 16_777_216
	maxIconsZipBytes    = 67_108_864
	syncMetaTimeout     = 30 * time.Second
	syncTtl             = 30 * time.Minute
	bgSyncRetryInterval = 30 * time.Second
)

var errHttpNotFound = errors.New("storeclient: http 404")

// LocalSnapshot provides an in-process store index snapshot and local icons directory (e.g. a local draft preview).
type LocalSnapshot struct {
	Index    *storeindex.Index
	IconsDir string
	SyncedAt time.Time
	Revision string
}

// StoreConfig describes one configured appleseum-store repository source.
type StoreConfig struct {
	Id            string
	Name          string
	Description   string
	Homepage      string
	IndexUrl      string
	StatsUrl      string
	Draft         bool
	LocalSnapshot func(ctx context.Context) (LocalSnapshot, error)
}

// Config configures the store client and background downloader.
type Config struct {
	DataDir       string
	Public        bool
	SharedLibrary bool
	Stores        []StoreConfig
	HttpClient    *http.Client
	Now           func() time.Time
	Report        func(string, error)
	SyncInterval  time.Duration
}

type storeMetaCache struct {
	ReleaseId     string `json:"releaseId"`
	SyncedAt      string `json:"syncedAt"`
	IconsSha256   string `json:"iconsSha256"`
	StatsSyncedAt string `json:"statsSyncedAt,omitempty"`
	StatsEtag     string `json:"statsEtag,omitempty"`
}

type storeEntry struct {
	cfg             StoreConfig
	dir             string
	mu              sync.RWMutex
	syncMu          sync.Mutex
	index           *storeindex.Index
	catalog         *catalogCache
	meta            storeMetaCache
	syncedAt        time.Time
	bundleStats     map[string]uint64
	statsSyncedAt   time.Time
	lastBgAttempt   time.Time
	syncing         bool
	bgSyncScheduled bool
	lastErr         fault.Code
	localRev        string
	localIndex      *storeindex.Index
	localCatalog    *catalogCache
	localIconsDir   string
	projectedRev    string
}

// Service manages cached store indexes, icons, and the store download worker pool.
type Service struct {
	db            *db.Db
	lib           *library.Service
	http          *http.Client
	now           func() time.Time
	report        func(string, error)
	syncInterval  time.Duration
	public        bool
	sharedLibrary bool

	defStoreId string
	order      []string
	stores     map[string]*storeEntry

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}
}

// DefSourceConfig returns the default public Appleseum Store source configuration.
func DefSourceConfig() StoreConfig {
	return StoreConfig{
		Id:          storeindex.DefStoreId,
		Name:        storeindex.DefStoreName,
		Description: storeindex.DefStoreDescription,
		Homepage:    storeindex.DefStoreHomepage,
		IndexUrl:    defStoreIndexUrl,
	}
}

// New initializes the store client from disk cache and starts its download workers.
func New(ctx context.Context, cfg Config, s *db.Db, lib *library.Service) (*Service, error) {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	report := cfg.Report
	if report == nil {
		report = func(string, error) {}
	}
	sources := cfg.Stores
	if len(sources) == 0 {
		sources = []StoreConfig{DefSourceConfig()}
	}
	syncInterval := cfg.SyncInterval
	if syncInterval == 0 {
		syncInterval = syncTtl
	}
	svcCtx, cancel := context.WithCancel(ctx)
	svc := &Service{
		db:            s,
		lib:           lib,
		http:          buildHttpClient(cfg.HttpClient),
		now:           now,
		report:        report,
		syncInterval:  syncInterval,
		public:        cfg.Public,
		sharedLibrary: cfg.SharedLibrary,
		stores:        make(map[string]*storeEntry, len(sources)),
		ctx:           svcCtx,
		cancel:        cancel,
		wake:          make(chan struct{}, library.AccountTransfers),
	}
	for i, src := range sources {
		if !wire.ValidStoreId(src.Id) || (src.IndexUrl == "" && src.LocalSnapshot == nil) {
			cancel()
			return nil, fmt.Errorf("storeclient: invalid store source %q", src.Id)
		}
		if _, dup := svc.stores[src.Id]; dup {
			continue
		}
		var dir string
		if src.LocalSnapshot == nil {
			owner, repo, _ := strings.Cut(src.Id, "/")
			dir = filepath.Join(cfg.DataDir, storesCacheDirName, owner+"__"+repo)
			if err := os.MkdirAll(filepath.Join(dir, iconsCacheDirName), 0o700); err != nil {
				cancel()
				return nil, err
			}
		}
		entry := &storeEntry{cfg: src, dir: dir}
		if src.LocalSnapshot == nil {
			entry.loadFromDisk(report)
		}
		svc.stores[src.Id] = entry
		svc.order = append(svc.order, src.Id)
		if i == 0 {
			svc.defStoreId = src.Id
		}
	}
	if s != nil {
		s.SetDefaultStore(svc.defStoreId)
		if err := s.PruneStoreProjections(svcCtx, svc.order); err != nil {
			cancel()
			return nil, err
		}
		for _, id := range svc.order {
			entry := svc.stores[id]
			if entry.cfg.LocalSnapshot != nil {
				_, _, _, _, _ = svc.localSnapshot(svcCtx, entry)
			} else {
				_ = svc.projectStore(svcCtx, id, entry.catalog)
			}
		}
	}
	for range library.AccountTransfers {
		svc.wg.Go(svc.work)
	}
	if s != nil {
		if queued, err := s.HasQueuedStoreDownloads(svcCtx); err == nil && queued {
			svc.Wake()
		}
	}
	if syncInterval > 0 {
		svc.wg.Go(func() { svc.syncLoop(syncInterval) })
	}
	return svc, nil
}

// Close stops background store workers and waits for active transfers to finish.
func (s *Service) Close() {
	s.cancel()
	s.wg.Wait()
}

// Busy reports whether any store index is syncing or store downloads are queued.
func (s *Service) Busy(ctx context.Context) bool {
	for _, entry := range s.stores {
		entry.mu.RLock()
		syncing := entry.syncing
		entry.mu.RUnlock()
		if syncing {
			return true
		}
	}
	if s.db == nil {
		return false
	}
	queued, err := s.db.HasQueuedStoreDownloads(ctx)
	return err == nil && queued
}

// Wake notifies the store download workers that queued tasks are ready.
func (s *Service) Wake() {
	for range library.AccountTransfers {
		select {
		case s.wake <- struct{}{}:
		default:
			return
		}
	}
}

func buildHttpClient(base *http.Client) *http.Client {
	var transport http.RoundTripper
	if base != nil && base.Transport != nil {
		transport = base.Transport
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return errors.New("unsupported redirect scheme")
			}
			crossOrigin := len(via) > 0 && (!strings.EqualFold(req.URL.Scheme, via[0].URL.Scheme) || !strings.EqualFold(req.URL.Host, via[0].URL.Host))
			rawlog.Log("store redirect hops=%d host=%s cross_origin=%t", len(via), req.URL.Host, crossOrigin)
			if crossOrigin {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
}

func (e *storeEntry) loadFromDisk(report func(string, error)) {
	var meta storeMetaCache
	var syncedAt, statsSyncedAt time.Time
	metaRaw, err := os.ReadFile(filepath.Join(e.dir, metaCacheFilename))
	if err == nil {
		if jsonErr := json.Unmarshal(metaRaw, &meta); jsonErr != nil {
			report("store_cache_meta", jsonErr)
		} else {
			if meta.SyncedAt != "" {
				if parsed, parseErr := time.Parse(time.RFC3339, meta.SyncedAt); parseErr != nil {
					report("store_cache_meta_time", parseErr)
				} else {
					syncedAt = parsed
				}
			}
			if meta.StatsSyncedAt != "" {
				if parsed, parseErr := time.Parse(time.RFC3339, meta.StatsSyncedAt); parseErr != nil {
					report("store_cache_stats_time", parseErr)
				} else {
					statsSyncedAt = parsed
				}
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		report("store_cache_meta_read", err)
	}
	bundleStats := loadStatsFromDisk(e.dir, report)
	if bundleStats == nil {
		statsSyncedAt = time.Time{}
		meta.StatsSyncedAt = ""
		meta.StatsEtag = ""
	}
	e.mu.Lock()
	e.bundleStats = bundleStats
	e.statsSyncedAt = statsSyncedAt
	e.mu.Unlock()

	indexRaw, err := os.ReadFile(filepath.Join(e.dir, indexCacheFilename))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			report("store_cache_index_read", err)
		}
		e.mu.Lock()
		e.meta = meta
		e.syncedAt = syncedAt
		e.mu.Unlock()
		return
	}
	idx, err := storeindex.DecodeYaml(indexRaw)
	if err != nil {
		report("store_cache_index_decode", err)
		return
	}
	e.setIndex(&idx, meta, syncedAt, "")
}

func (e *storeEntry) setIndex(idx *storeindex.Index, meta storeMetaCache, syncedAt time.Time, lastErr fault.Code) *catalogCache {
	e.mu.RLock()
	stats := e.bundleStats
	e.mu.RUnlock()
	cat := buildCatalogCache(idx, stats)
	e.mu.Lock()
	e.index = idx
	e.catalog = cat
	e.meta = meta
	e.syncedAt = syncedAt
	e.lastErr = lastErr
	e.mu.Unlock()
	return cat
}

func (s *Service) snapshotInfo(ctx context.Context, e *storeEntry) wire.StoreSourceInfo {
	if e.cfg.LocalSnapshot != nil {
		_, _, _, info, _ := s.localSnapshot(ctx, e)
		return info
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return buildSourceInfo(e.cfg, e.index, e.catalog, e.meta, e.syncing, e.lastErr)
}

func (s *Service) localSnapshot(ctx context.Context, e *storeEntry) (*storeindex.Index, *catalogCache, string, wire.StoreSourceInfo, error) {
	snap, err := e.cfg.LocalSnapshot(ctx)
	if err != nil {
		info := buildSourceInfo(e.cfg, nil, nil, storeMetaCache{}, false, fault.Of(err))
		return nil, nil, "", info, err
	}
	var syncedAtStr string
	if !snap.SyncedAt.IsZero() {
		syncedAtStr = snap.SyncedAt.UTC().Format(time.RFC3339)
	}
	meta := storeMetaCache{SyncedAt: syncedAtStr}
	if snap.Revision != "" {
		e.mu.RLock()
		ready := e.localRev == snap.Revision && e.localCatalog != nil && e.localIconsDir == snap.IconsDir && e.projectedRev == snap.Revision
		idx := e.localIndex
		cat := e.localCatalog
		e.mu.RUnlock()
		if ready {
			info := buildSourceInfo(e.cfg, idx, cat, meta, false, "")
			return idx, cat, snap.IconsDir, info, nil
		}
	}

	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	var idx *storeindex.Index
	var cat *catalogCache
	var needsProj bool
	if snap.Revision != "" {
		e.mu.RLock()
		if e.localRev == snap.Revision && e.localCatalog != nil && e.localIconsDir == snap.IconsDir {
			idx = e.localIndex
			cat = e.localCatalog
			needsProj = e.projectedRev != snap.Revision
		}
		e.mu.RUnlock()
	}
	if cat == nil {
		idx = snap.Index
		cat = buildCatalogCache(snap.Index, nil)
		needsProj = true
	}
	projErr := error(nil)
	if needsProj {
		projErr = s.projectStore(ctx, e.cfg.Id, cat)
	}
	if snap.Revision != "" {
		e.mu.Lock()
		e.localRev = snap.Revision
		e.localIndex = idx
		e.localCatalog = cat
		e.localIconsDir = snap.IconsDir
		if projErr == nil {
			e.projectedRev = snap.Revision
		}
		e.mu.Unlock()
	}
	info := buildSourceInfo(e.cfg, idx, cat, meta, false, "")
	return idx, cat, snap.IconsDir, info, nil
}

func buildSourceInfo(cfg StoreConfig, idx *storeindex.Index, cat *catalogCache, meta storeMetaCache, syncing bool, lastErr fault.Code) wire.StoreSourceInfo {
	info := wire.StoreSourceInfo{
		Id:          cfg.Id,
		Name:        cfg.Name,
		Description: cfg.Description,
		Homepage:    cfg.Homepage,
		ReleaseId:   meta.ReleaseId,
		SyncedAt:    meta.SyncedAt,
		Syncing:     syncing,
		Draft:       cfg.Draft,
		Error:       lastErr,
	}
	if idx != nil {
		if idx.Store.Name != "" {
			info.Name = idx.Store.Name
		}
		if idx.Store.Description != "" {
			info.Description = idx.Store.Description
		}
		if idx.Store.Homepage != "" {
			info.Homepage = idx.Store.Homepage
		}
		if idx.ReleaseId != "" {
			info.ReleaseId = idx.ReleaseId
		}
	}
	if cat != nil {
		info.AppCount = len(cat.entries)
	}
	return info
}

func (s *Service) resolveEntry(storeId string) (*storeEntry, error) {
	if storeId == "" {
		storeId = s.defStoreId
	}
	entry, ok := s.stores[storeId]
	if !ok {
		return nil, fault.NotFound
	}
	return entry, nil
}

// resolveCatalog ensures the store index is loaded and returns its catalogCache, index, and local icons dir.
func (s *Service) resolveCatalog(ctx context.Context, storeId string) (*storeEntry, *storeindex.Index, *catalogCache, string, error) {
	entry, err := s.resolveEntry(storeId)
	if err != nil {
		return nil, nil, nil, "", err
	}
	if entry.cfg.LocalSnapshot != nil {
		idx, cat, iconsDir, _, err := s.localSnapshot(ctx, entry)
		if err != nil {
			return nil, nil, nil, "", err
		}
		return entry, idx, cat, iconsDir, nil
	}

	ttl := s.syncInterval
	if ttl <= 0 {
		ttl = syncTtl
	}
	entry.mu.Lock()
	idx := entry.index
	cat := entry.catalog
	stale := idx == nil || entry.syncedAt.IsZero() || s.now().Sub(entry.syncedAt) >= ttl
	shouldBgSync := idx != nil && stale && !entry.syncing && !entry.bgSyncScheduled &&
		(entry.lastBgAttempt.IsZero() || s.now().Sub(entry.lastBgAttempt) >= bgSyncRetryInterval)
	if shouldBgSync {
		entry.bgSyncScheduled = true
		entry.lastBgAttempt = s.now()
	}
	entry.mu.Unlock()

	iconsDir := filepath.Join(entry.dir, iconsCacheDirName)
	if idx != nil && cat != nil && !stale {
		return entry, idx, cat, iconsDir, nil
	}
	if idx != nil && cat != nil && stale {
		// Serve the cached index immediately while refreshing in the background.
		if shouldBgSync {
			s.wg.Go(func() {
				defer func() {
					entry.mu.Lock()
					entry.bgSyncScheduled = false
					entry.mu.Unlock()
				}()
				bgCtx, cancel := context.WithTimeout(s.ctx, syncMetaTimeout*2)
				defer cancel()
				_ = s.syncEntry(bgCtx, entry, false, false)
			})
		}
		return entry, idx, cat, iconsDir, nil
	}
	if err := s.syncEntry(ctx, entry, false, false); err != nil {
		return nil, nil, nil, "", err
	}
	entry.mu.RLock()
	idx = entry.index
	cat = entry.catalog
	lastErr := entry.lastErr
	entry.mu.RUnlock()
	if idx == nil || cat == nil {
		if lastErr != "" {
			return nil, nil, nil, "", lastErr
		}
		return nil, nil, nil, "", fault.StoreUnavailable
	}
	return entry, idx, cat, iconsDir, nil
}

// Refresh forces an immediate index and icons sync for storeId.
func (s *Service) Refresh(ctx context.Context, storeId string) (wire.StoreSourceInfo, error) {
	entry, err := s.resolveEntry(storeId)
	if err != nil {
		return wire.StoreSourceInfo{}, err
	}
	if entry.cfg.LocalSnapshot != nil {
		_, _, _, info, err := s.localSnapshot(ctx, entry)
		if err != nil {
			return wire.StoreSourceInfo{}, err
		}
		return info, nil
	}
	if err := s.syncEntry(ctx, entry, true, true); err != nil {
		return wire.StoreSourceInfo{}, err
	}
	return s.snapshotInfo(ctx, entry), nil
}

func (s *Service) syncLoop(interval time.Duration) {
	syncAll := func(forceStats bool) {
		for _, id := range s.order {
			if s.ctx.Err() != nil {
				return
			}
			entry := s.stores[id]
			if entry == nil || entry.cfg.LocalSnapshot != nil {
				continue
			}
			bgCtx, cancel := context.WithTimeout(s.ctx, syncMetaTimeout*2)
			_ = s.syncEntry(bgCtx, entry, false, forceStats)
			cancel()
		}
	}
	syncAll(true)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			syncAll(false)
		}
	}
}

func (s *Service) syncEntry(ctx context.Context, entry *storeEntry, force, forceStats bool) error {
	if entry.cfg.LocalSnapshot != nil {
		return nil
	}
	entry.syncMu.Lock()
	defer entry.syncMu.Unlock()

	ttl := s.syncInterval
	if ttl <= 0 {
		ttl = syncTtl
	}
	entry.mu.RLock()
	hasIndex := entry.index != nil
	fresh := hasIndex && !entry.syncedAt.IsZero() && s.now().Sub(entry.syncedAt) < ttl
	prevMeta := entry.meta
	entry.mu.RUnlock()
	if !force && fresh {
		if statsUrl, prevEtag, ok := s.shouldFetchStats(entry, forceStats); ok {
			res := s.fetchStats(ctx, statsUrl, prevEtag)
			s.applyStatsOutcome(entry, res, s.now().UTC(), true)
		}
		return nil
	}

	entry.mu.Lock()
	entry.syncing = true
	entry.mu.Unlock()
	defer func() {
		entry.mu.Lock()
		entry.syncing = false
		entry.mu.Unlock()
	}()

	var statsWg sync.WaitGroup
	var statsRes statsFetchResult
	if statsUrl, prevEtag, ok := s.shouldFetchStats(entry, force || forceStats); ok {
		statsWg.Go(func() {
			statsRes = s.fetchStats(ctx, statsUrl, prevEtag)
		})
	}

	idx, rawYaml, err := s.fetchIndex(ctx, entry.cfg.IndexUrl)
	statsWg.Wait()
	if err != nil {
		if errors.Is(err, errHttpNotFound) {
			_ = os.Remove(filepath.Join(entry.dir, indexCacheFilename))
			if pruneErr := pruneIconsDir(filepath.Join(entry.dir, iconsCacheDirName), nil); pruneErr != nil && !errors.Is(pruneErr, os.ErrNotExist) {
				s.report("store_sync_prune_icons", pruneErr)
			}
			emptyIdx := storeindex.Index{
				Version: storeindex.FormatVersion,
				Store: storeindex.StoreMeta{
					Id:          entry.cfg.Id,
					Name:        entry.cfg.Name,
					Description: entry.cfg.Description,
					Homepage:    entry.cfg.Homepage,
				},
				Bundles: []storeindex.Bundle{},
			}
			nowUtc := s.now().UTC()
			s.applyStatsOutcome(entry, statsRes, nowUtc, false)
			entry.mu.RLock()
			nextMeta := entry.meta
			entry.mu.RUnlock()
			nextMeta.ReleaseId = ""
			nextMeta.SyncedAt = nowUtc.Format(time.RFC3339)
			nextMeta.IconsSha256 = ""
			s.writeMetaBestEffort(entry.dir, nextMeta)
			cat := entry.setIndex(&emptyIdx, nextMeta, nowUtc, "")
			_ = s.projectStore(ctx, entry.cfg.Id, cat)
			return nil
		}
		s.applyStatsOutcome(entry, statsRes, s.now().UTC(), true)
		code := fault.StoreUnavailable
		if errors.Is(err, storeindex.ErrUnsupportedVersion) {
			code = fault.StoreUnsupportedVersion
		}
		entry.mu.Lock()
		entry.lastErr = code
		entry.mu.Unlock()
		s.report("store_sync_index", err)
		return code
	}

	iconsSha := prevMeta.IconsSha256
	if idx.IconsSha256 != "" {
		needIcons := idx.IconsSha256 != prevMeta.IconsSha256 || !iconsPresent(entry.dir, idx)
		if needIcons {
			iconsUrl := strings.TrimRight(idx.Store.FilesUrl, "/") + "/" + idx.ReleaseId + "/" + storeindex.IconsArchiveFilename
			if err := s.fetchAndInstallIcons(ctx, entry.dir, iconsUrl, idx.IconsSha256); err != nil {
				s.applyStatsOutcome(entry, statsRes, s.now().UTC(), true)
				entry.mu.Lock()
				entry.lastErr = fault.StoreUnavailable
				entry.mu.Unlock()
				s.report("store_sync_icons", err)
				return fault.StoreUnavailable
			}
			iconsSha = idx.IconsSha256
		}
	} else {
		iconsSha = ""
		if err := pruneIconsDir(filepath.Join(entry.dir, iconsCacheDirName), nil); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.report("store_sync_prune_icons", err)
		}
	}

	failCache := func(op string, err error) error {
		code := fault.Of(err)
		entry.mu.Lock()
		entry.lastErr = code
		entry.mu.Unlock()
		s.report(op, err)
		return err
	}

	nowUtc := s.now().UTC()
	s.applyStatsOutcome(entry, statsRes, nowUtc, false)
	entry.mu.RLock()
	nextMeta := entry.meta
	entry.mu.RUnlock()
	nextMeta.ReleaseId = idx.ReleaseId
	nextMeta.SyncedAt = nowUtc.Format(time.RFC3339)
	nextMeta.IconsSha256 = iconsSha
	if err := fsutil.WriteFileAtomic(filepath.Join(entry.dir, indexCacheFilename), rawYaml); err != nil {
		return failCache("store_sync_write_index", err)
	}
	metaBytes, err := json.Marshal(nextMeta)
	if err != nil {
		return failCache("store_sync_encode_meta", err)
	}
	if err := fsutil.WriteFileAtomic(filepath.Join(entry.dir, metaCacheFilename), metaBytes); err != nil {
		return failCache("store_sync_write_meta", err)
	}

	cat := entry.setIndex(&idx, nextMeta, nowUtc, "")
	_ = s.projectStore(ctx, entry.cfg.Id, cat)
	return nil
}

func (s *Service) fetchIndex(ctx context.Context, rawUrl string) (storeindex.Index, []byte, error) {
	rawZip, err := s.fetchBytes(ctx, rawUrl, maxIndexZipBytes)
	if err != nil {
		return storeindex.Index{}, nil, err
	}
	idx, rawYaml, err := storeindex.ReadIndexZipRaw(rawZip)
	if err != nil {
		return storeindex.Index{}, nil, err
	}
	return idx, rawYaml, nil
}

func (s *Service) fetchAndInstallIcons(ctx context.Context, storeDir, rawUrl, expectedSha256 string) error {
	raw, err := s.fetchBytes(ctx, rawUrl, maxIconsZipBytes)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), expectedSha256) {
		return fmt.Errorf("storeclient: icons.zip sha256 mismatch")
	}
	icons, err := storeindex.ReadIconsZip(raw)
	if err != nil {
		return err
	}
	iconsDir := filepath.Join(storeDir, iconsCacheDirName)
	for name, data := range icons {
		if err := fsutil.WriteFileAtomic(filepath.Join(iconsDir, name), data); err != nil {
			return err
		}
	}
	return pruneIconsDir(iconsDir, icons)
}

func (s *Service) fetchBytes(ctx context.Context, rawUrl string, limit int64) ([]byte, error) {
	raw, _, _, err := s.fetchConditional(ctx, rawUrl, "", syncMetaTimeout, limit)
	return raw, err
}

func (s *Service) fetchConditional(ctx context.Context, rawUrl, etag string, timeout time.Duration, limit int64) ([]byte, string, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawUrl, nil)
	if err != nil {
		return nil, "", false, err
	}
	req.Header.Set("User-Agent", storeUserAgent)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, "", false, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, etag, true, nil
	case http.StatusNotFound:
		return nil, "", false, fmt.Errorf("storeclient: GET %s returned %d: %w", rawUrl, resp.StatusCode, errHttpNotFound)
	case http.StatusOK:
	default:
		return nil, "", false, fmt.Errorf("storeclient: GET %s returned %d", rawUrl, resp.StatusCode)
	}

	if resp.ContentLength > limit {
		return nil, "", false, fmt.Errorf("storeclient: response exceeds limit %d", limit)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", false, err
	}
	if int64(len(raw)) > limit {
		return nil, "", false, fmt.Errorf("storeclient: response exceeds limit %d", limit)
	}
	return raw, resp.Header.Get("ETag"), false, nil
}

func iconsPresent(storeDir string, idx storeindex.Index) bool {
	iconsDir := filepath.Join(storeDir, iconsCacheDirName)
	for _, name := range storeindex.ReferencedIcons(idx) {
		if info, err := os.Stat(filepath.Join(iconsDir, name)); err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func pruneIconsDir(iconsDir string, keep map[string][]byte) error {
	entries, err := os.ReadDir(iconsDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if keep == nil || keep[entry.Name()] == nil {
			if err := os.Remove(filepath.Join(iconsDir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
