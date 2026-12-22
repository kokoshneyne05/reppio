package storeclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"appleseum/backend/internal/fsutil"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/wire"
)

const (
	statsFormatVersion = 1
	statsCacheFilename = "stats.yaml"
	statsSyncTtl       = time.Hour
	statsFetchTimeout  = 10 * time.Second
	maxStatsYamlBytes  = 4_194_304
	defStatsUrlFmt     = "https://raw.githubusercontent.com/%s/stats/stats.yaml"
)

type statsFetchResult struct {
	attempted   bool
	raw         []byte
	etag        string
	notModified bool
	err         error
}

func resolveStatsUrl(cfg StoreConfig) string {
	if cfg.LocalSnapshot != nil {
		return ""
	}
	if u := strings.TrimSpace(cfg.StatsUrl); u != "" {
		return u
	}
	if u, err := url.Parse(strings.TrimSpace(cfg.IndexUrl)); err == nil && wire.ValidStoreId(cfg.Id) && strings.EqualFold(u.Hostname(), "github.com") {
		return fmt.Sprintf(defStatsUrlFmt, cfg.Id)
	}
	return ""
}

func decodeStatsYaml(raw []byte) (map[string]uint64, error) {
	var doc struct {
		Version     uint64 `yaml:"version"`
		GeneratedAt string `yaml:"generatedAt"`
		Bundles     map[string]struct {
			Total uint64 `yaml:"total"`
		} `yaml:"bundles"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if doc.Version != statsFormatVersion {
		return nil, fmt.Errorf("storeclient: unsupported stats version %d", doc.Version)
	}
	out := make(map[string]uint64, len(doc.Bundles))
	for bundleId, entry := range doc.Bundles {
		if bundleId != "" && entry.Total > 0 {
			out[bundleId] = entry.Total
		}
	}
	return out, nil
}

func loadStatsFromDisk(dir string, report func(string, error)) map[string]uint64 {
	raw, err := os.ReadFile(filepath.Join(dir, statsCacheFilename))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			report("store_cache_stats_read", err)
		}
		return nil
	}
	stats, err := decodeStatsYaml(raw)
	if err != nil {
		report("store_cache_stats_decode", err)
		return nil
	}
	return stats
}

func (s *Service) shouldFetchStats(entry *storeEntry, force bool) (string, string, bool) {
	statsUrl := resolveStatsUrl(entry.cfg)
	if statsUrl == "" {
		return "", "", false
	}
	entry.mu.RLock()
	fresh := !entry.statsSyncedAt.IsZero() && s.now().Sub(entry.statsSyncedAt) < statsSyncTtl
	etag := entry.meta.StatsEtag
	entry.mu.RUnlock()
	if !force && fresh {
		return "", "", false
	}
	return statsUrl, etag, true
}

func (s *Service) fetchStats(ctx context.Context, rawUrl, etag string) statsFetchResult {
	raw, nextEtag, notModified, err := s.fetchConditional(ctx, rawUrl, etag, statsFetchTimeout, maxStatsYamlBytes)
	return statsFetchResult{attempted: true, raw: raw, etag: nextEtag, notModified: notModified, err: err}
}

// applyStatsOutcome updates cached bundle popularity best-effort without failing catalog sync.
func (s *Service) applyStatsOutcome(entry *storeEntry, res statsFetchResult, nowUtc time.Time, persistAndRebuild bool) {
	if !res.attempted {
		return
	}
	var nextStats map[string]uint64
	var nextEtag string
	rebuildCatalog := false

	switch {
	case errors.Is(res.err, errHttpNotFound):
		rawlog.Log("store stats not found store=%s", entry.cfg.Id)
		_ = os.Remove(filepath.Join(entry.dir, statsCacheFilename))
		entry.mu.RLock()
		rebuildCatalog = len(entry.bundleStats) > 0
		entry.mu.RUnlock()
	case res.err != nil:
		s.report("store_sync_stats", res.err)
		return
	case res.notModified:
		entry.mu.Lock()
		entry.statsSyncedAt = nowUtc
		entry.meta.StatsSyncedAt = nowUtc.UTC().Format(time.RFC3339)
		meta := entry.meta
		entry.mu.Unlock()
		if persistAndRebuild {
			s.writeMetaBestEffort(entry.dir, meta)
		}
		return
	default:
		parsed, err := decodeStatsYaml(res.raw)
		if err != nil {
			s.report("store_sync_stats_decode", err)
			return
		}
		if err := fsutil.WriteFileAtomic(filepath.Join(entry.dir, statsCacheFilename), res.raw); err != nil {
			s.report("store_sync_write_stats", err)
			return
		}
		nextStats = parsed
		nextEtag = res.etag
		rebuildCatalog = true
	}

	entry.mu.Lock()
	entry.bundleStats = nextStats
	entry.statsSyncedAt = nowUtc
	entry.meta.StatsSyncedAt = nowUtc.UTC().Format(time.RFC3339)
	entry.meta.StatsEtag = nextEtag
	idx := entry.index
	meta := entry.meta
	entry.mu.Unlock()

	if !persistAndRebuild {
		return
	}
	if idx != nil && rebuildCatalog {
		cat := buildCatalogCache(idx, nextStats)
		entry.mu.Lock()
		if entry.index == idx {
			entry.catalog = cat
		}
		entry.mu.Unlock()
	}
	s.writeMetaBestEffort(entry.dir, meta)
}

func (s *Service) writeMetaBestEffort(storeDir string, meta storeMetaCache) {
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		s.report("store_sync_encode_meta", err)
		return
	}
	if err := fsutil.WriteFileAtomic(filepath.Join(storeDir, metaCacheFilename), metaBytes); err != nil {
		s.report("store_sync_write_meta", err)
	}
}
