package storeadmin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"appleseum/backend/internal/account"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

// Config configures the local store administration service.
type Config struct {
	DataDir    string
	LocalKey   []byte
	DefRepo    string
	EnvToken   string
	ApiBaseUrl string
	HttpClient *http.Client
	Now        func() time.Time
	InspectFn  InspectIpaFunc
}

type repoMutex struct {
	mut sync.Mutex
	rw  sync.RWMutex
}

// Service manages local store workspaces and GitHub draft/published releases.
type Service struct {
	cfg       Config
	localKey  []byte
	defOwner  string
	defRepo   string
	gh        *githubClient
	now       func() time.Time
	inspectFn InspectIpaFunc

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu         sync.Mutex
	closed     bool
	locks      map[string]*repoMutex
	dbs        map[string]*db.StoreAdminDb
	pushes     map[string]*pushJob
	defSnapRev string
	defSnapIdx *storeindex.Index
}

// New creates a store administration service and ensures the default store workspace exists.
func New(cfg Config) (*Service, error) {
	defSlug := strings.TrimSpace(cfg.DefRepo)
	if defSlug == "" {
		defSlug = storeindex.DefStoreId
	}
	defOwner, defRepo, err := splitRepoSlug(defSlug)
	if err != nil {
		return nil, err
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	inspectFn := cfg.InspectFn
	if inspectFn == nil {
		inspectFn = defInspectIpa
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		cfg:       cfg,
		localKey:  bytes.Clone(cfg.LocalKey),
		defOwner:  defOwner,
		defRepo:   defRepo,
		gh:        newGithubClient(cfg.ApiBaseUrl, cfg.HttpClient),
		now:       now,
		inspectFn: inspectFn,
		ctx:       ctx,
		cancel:    cancel,
		locks:     make(map[string]*repoMutex),
		dbs:       make(map[string]*db.StoreAdminDb),
		pushes:    make(map[string]*pushJob),
	}
	if _, err := s.openCreateDb(defOwner, defRepo); err != nil {
		_ = s.Close()
		return nil, err
	}
	clearStagedIpas(s.UploadsDir())
	return s, nil
}

// BeginShutdown stops accepting new background pushes and cancels any active push jobs.
func (s *Service) BeginShutdown() {
	s.mu.Lock()
	s.closed = true
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Close cancels active background pushes, waits for them to finish, closes all open store databases, and wipes the in-memory encryption key copy.
func (s *Service) Close() error {
	s.BeginShutdown()
	s.wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for k, conn := range s.dbs {
		errs = append(errs, conn.Close())
		delete(s.dbs, k)
	}
	clear(s.localKey)
	return errors.Join(errs...)
}

// ListStores lists all locally initialized store workspaces without exposing tokens.
func (s *Service) ListStores(ctx context.Context) (wire.StoreList, error) {
	refs, err := db.ListStoreAdminRepos(s.cfg.DataDir)
	if err != nil {
		return wire.StoreList{}, err
	}
	summaries := make([]wire.StoreRepoSummary, 0, len(refs))
	for _, ref := range refs {
		slug := ref.Owner + "/" + ref.Repo
		lk := s.repoLock(slug)
		lk.rw.RLock()
		storeDb, openErr := s.openExistingDb(ref.Owner, ref.Repo)
		if openErr != nil {
			lk.rw.RUnlock()
			if errors.Is(openErr, fault.NotFound) {
				continue
			}
			return wire.StoreList{}, openErr
		}
		st, loadErr := storeDb.LoadState(ctx)
		_, tokenSource := s.resolveToken(st, ref.Owner, ref.Repo)
		lk.rw.RUnlock()
		if loadErr != nil {
			return wire.StoreList{}, loadErr
		}
		releaseId := st.DraftTag
		if releaseId == "" {
			releaseId = st.LatestTag
		}
		pending, err := decodePending(st.PendingJson)
		if err != nil {
			return wire.StoreList{}, err
		}
		summaries = append(summaries, wire.StoreRepoSummary{
			Owner:           ref.Owner,
			Repo:            ref.Repo,
			Id:              slug,
			HasToken:        tokenSource != wire.StoreTokenNone,
			TokenSource:     tokenSource,
			ReleaseId:       releaseId,
			HasDraft:        st.DraftReleaseId != 0,
			HasLocalChanges: st.LocalDirty,
			PendingUploads:  len(pending.UploadAssets),
			SyncedAt:        st.SyncedAt,
		})
	}
	return wire.StoreList{
		Stores:  summaries,
		DefRepo: s.defOwner + "/" + s.defRepo,
	}, nil
}

// AddStore initializes a workspace directory and store.db for owner/repo.
func (s *Service) AddStore(ctx context.Context, owner, repo string) (wire.StoreOverview, error) {
	end := rawlog.Begin("store-admin add store")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		rawlog.Log("store-admin add store error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("store-admin add store error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer lk.mut.Unlock()
	lk.rw.Lock()
	defer lk.rw.Unlock()

	storeDb, err := s.openCreateDb(owner, repo)
	if err != nil {
		rawlog.Log("store-admin add store error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	ov, err := s.overviewLocked(ctx, storeDb, owner, repo)
	rawlog.Log("store-admin add store error=%s", faultOrError(err))
	return ov, err
}

// RemoveStore deletes the local workspace for owner/repo without touching GitHub.
func (s *Service) RemoveStore(owner, repo string) error {
	end := rawlog.Begin("store-admin remove store")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		rawlog.Log("store-admin remove store error=%s", faultOrError(err))
		return err
	}
	slug := owner + "/" + repo
	lk, err := s.lockMutation(slug)
	if err != nil {
		rawlog.Log("store-admin remove store error=%s", faultOrError(err))
		return err
	}
	defer lk.mut.Unlock()
	lk.rw.Lock()
	defer lk.rw.Unlock()

	s.mu.Lock()
	if conn, ok := s.dbs[slug]; ok {
		_ = conn.Close()
		delete(s.dbs, slug)
	}
	if slug == s.defOwner+"/"+s.defRepo {
		s.defSnapRev = ""
		s.defSnapIdx = nil
	}
	s.mu.Unlock()

	err = db.DeleteStoreAdminDir(s.cfg.DataDir, owner, repo)
	s.mu.Lock()
	delete(s.locks, slug)
	delete(s.pushes, slug)
	s.mu.Unlock()
	rawlog.Log("store-admin remove store error=%s", faultOrError(err))
	return err
}

// UploadsDir returns the temporary directory used to stage incoming admin IPA uploads.
func (s *Service) UploadsDir() string {
	return filepath.Join(s.cfg.DataDir, "store-admin", ".uploads")
}

// Overview returns the locally cached overview for owner/repo without secrets.
func (s *Service) Overview(ctx context.Context, owner, repo string) (wire.StoreOverview, error) {
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	lk := s.repoLock(owner + "/" + repo)
	lk.rw.RLock()
	defer lk.rw.RUnlock()
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		return wire.StoreOverview{}, err
	}
	return s.overviewLocked(ctx, storeDb, owner, repo)
}

// DefSnapshot returns the default repository's working draft index, local icons directory, last sync time, and content revision.
func (s *Service) DefSnapshot(ctx context.Context) (*storeindex.Index, string, time.Time, string, error) {
	lk := s.repoLock(s.defOwner + "/" + s.defRepo)
	lk.rw.RLock()
	defer lk.rw.RUnlock()
	storeDb, err := s.openExistingDb(s.defOwner, s.defRepo)
	if err != nil {
		if fault.Is(err, fault.NotFound) {
			s.mu.Lock()
			s.defSnapRev = ""
			s.defSnapIdx = nil
			s.mu.Unlock()
			return nil, "", time.Time{}, "empty", nil
		}
		return nil, "", time.Time{}, "", err
	}
	st, err := storeDb.LoadState(ctx)
	if err != nil {
		return nil, "", time.Time{}, "", err
	}
	var syncedAt time.Time
	if st.SyncedAt != "" {
		if parsed, parseErr := time.Parse(time.RFC3339, st.SyncedAt); parseErr == nil {
			syncedAt = parsed
		}
	}
	hasDraft := st.DraftReleaseId != 0 || st.DraftTag != "" || st.LocalDirty
	if !hasDraft || len(st.IndexYaml) == 0 {
		s.mu.Lock()
		s.defSnapRev = ""
		s.defSnapIdx = nil
		s.mu.Unlock()
		return nil, storeDb.IconsDir(), syncedAt, "empty", nil
	}
	rev := sha256Hex(st.IndexYaml)
	s.mu.Lock()
	if s.defSnapIdx != nil && s.defSnapRev == rev {
		idx := s.defSnapIdx
		s.mu.Unlock()
		return idx, storeDb.IconsDir(), syncedAt, rev, nil
	}
	s.mu.Unlock()
	parsed, err := storeindex.DecodeYaml(st.IndexYaml)
	if errors.Is(err, storeindex.ErrLegacyFormatVersion) {
		return nil, storeDb.IconsDir(), syncedAt, "empty", nil
	}
	if err != nil {
		return nil, "", time.Time{}, "", err
	}
	s.mu.Lock()
	s.defSnapRev = rev
	s.defSnapIdx = &parsed
	s.mu.Unlock()
	return &parsed, storeDb.IconsDir(), syncedAt, rev, nil
}

// SetToken verifies GitHub write access and only then encrypts and stores the PAT in store.db.
func (s *Service) SetToken(ctx context.Context, owner, repo, rawToken string) (wire.StoreTokenCheckResult, error) {
	end := rawlog.Begin("store-admin set token")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return wire.StoreTokenCheckResult{}, fault.InvalidRequest
	}
	if len(s.localKey) != account.KeySize {
		err := errors.New("storeadmin: local encryption key is unavailable")
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	slug := owner + "/" + repo
	if err := s.requireNotPushing(slug); err != nil {
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	lk := s.repoLock(slug)
	lk.rw.RLock()
	if _, err := s.openExistingDb(owner, repo); err != nil {
		lk.rw.RUnlock()
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	lk.rw.RUnlock()

	check := toWireTokenCheck(s.gh.checkAccess(ctx, token, owner, repo))
	if !check.Ok || !check.CanWrite {
		rawlog.Log("store-admin set token ok=%t can_write=%t saved=false", check.Ok, check.CanWrite)
		return check, nil
	}
	sealed, err := account.SealStoreToken(s.localKey, slug, token)
	if err != nil {
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}

	lk, err = s.lockMutation(slug)
	if err != nil {
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	defer lk.mut.Unlock()
	lk.rw.Lock()
	defer lk.rw.Unlock()
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	if err := storeDb.SaveToken(ctx, sealed); err != nil {
		rawlog.Log("store-admin set token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	rawlog.Log("store-admin set token ok=true can_write=true saved=true")
	return check, nil
}

// DeleteToken removes any stored encrypted token for owner/repo.
func (s *Service) DeleteToken(ctx context.Context, owner, repo string) error {
	end := rawlog.Begin("store-admin delete token")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("store-admin delete token error=%s", faultOrError(err))
		return err
	}
	defer lk.mut.Unlock()
	lk.rw.Lock()
	defer lk.rw.Unlock()
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		rawlog.Log("store-admin delete token error=%s", faultOrError(err))
		return err
	}
	err = storeDb.DeleteToken(ctx)
	rawlog.Log("store-admin delete token error=%s", faultOrError(err))
	return err
}

// CheckToken tests the configured token's access to owner/repo on GitHub.
func (s *Service) CheckToken(ctx context.Context, owner, repo string) (wire.StoreTokenCheckResult, error) {
	end := rawlog.Begin("store-admin check token")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreTokenCheckResult{}, err
	}
	lk := s.repoLock(owner + "/" + repo)
	lk.rw.RLock()
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		lk.rw.RUnlock()
		rawlog.Log("store-admin check token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	st, err := storeDb.LoadState(ctx)
	lk.rw.RUnlock()
	if err != nil {
		rawlog.Log("store-admin check token error=%s", faultOrError(err))
		return wire.StoreTokenCheckResult{}, err
	}
	token, source := s.resolveToken(st, owner, repo)
	defer func() { token = "" }()
	res := toWireTokenCheck(s.gh.checkAccess(ctx, token, owner, repo))
	rawlog.Log("store-admin check token source=%s ok=%t can_write=%t", source, res.Ok, res.CanWrite)
	return res, nil
}

// IconBytes returns cached icon PNG bytes for owner/repo.
func (s *Service) IconBytes(owner, repo, name string) ([]byte, error) {
	if err := validateRepo(owner, repo); err != nil {
		return nil, err
	}
	if !storeindex.ValidIconName(name) {
		return nil, fault.NotFound
	}
	lk := s.repoLock(owner + "/" + repo)
	lk.rw.RLock()
	storeDb, err := s.openExistingDb(owner, repo)
	lk.rw.RUnlock()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(storeDb.IconsDir(), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fault.NotFound
	}
	return raw, err
}

func (s *Service) overviewLocked(ctx context.Context, storeDb *db.StoreAdminDb, owner, repo string) (wire.StoreOverview, error) {
	st, err := storeDb.LoadState(ctx)
	if err != nil {
		return wire.StoreOverview{}, err
	}
	_, tokenSource := s.resolveToken(st, owner, repo)

	pending, err := decodePending(st.PendingJson)
	if err != nil {
		return wire.StoreOverview{}, err
	}
	var idxPtr *storeindex.Index
	var diff storeindex.ReleaseDiff
	var changes storeindex.EntityChanges
	var releaseNotes string
	draftPaths := []string{}
	draftReleaseId := st.DraftTag

	if len(st.IndexYaml) > 0 {
		parsedPtr, err := decodeOptionalIndex(st.IndexYaml)
		if err != nil {
			return wire.StoreOverview{}, err
		}
		if parsedPtr != nil {
			parsed := *parsedPtr
			latestIdx, err := decodeOptionalIndex(st.LatestIndexYaml)
			if err != nil {
				return wire.StoreOverview{}, err
			}
			idxPtr = &parsed
			if draftReleaseId == "" && st.LocalDirty && parsed.ReleaseId != "" && parsed.ReleaseId != st.LatestTag {
				draftReleaseId = parsed.ReleaseId
			}
			remotePrefix := ""
			if st.DraftTag != "" {
				remotePrefix = st.DraftTag + "/"
			}
			localPrefix := ""
			if st.LocalDirty && parsed.ReleaseId != "" && parsed.ReleaseId != st.LatestTag {
				localPrefix = parsed.ReleaseId + "/"
			}
			for _, b := range parsed.Bundles {
				for _, ver := range b.Versions {
					if (remotePrefix != "" && strings.HasPrefix(ver.File.Path, remotePrefix)) ||
						(localPrefix != "" && strings.HasPrefix(ver.File.Path, localPrefix)) {
						draftPaths = append(draftPaths, ver.File.Path)
					}
				}
			}
			if latestIdx != nil || st.LatestTag == "" {
				diff = storeindex.ComputeDiff(latestIdx, parsed)
				changes = storeindex.ComputeEntityChanges(latestIdx, parsed)
			} else {
				for _, b := range parsed.Bundles {
					bundleUpdated := false
					for _, ver := range b.Versions {
						if (remotePrefix != "" && strings.HasPrefix(ver.File.Path, remotePrefix)) ||
							(localPrefix != "" && strings.HasPrefix(ver.File.Path, localPrefix)) {
							diff.Added = append(diff.Added, storeindex.VersionRef{
								BundleId: b.Id,
								Version:  ver.Version,
								Build:    ver.Build,
							})
							bundleUpdated = true
						}
					}
					if bundleUpdated {
						changes.BundlesUpdated = append(changes.BundlesUpdated, b.Id)
					}
				}
			}
			releaseNotes = storeindex.FormatReleaseNotes(parsed, latestIdx, diff)
		}
	}

	draftUrl := ""
	if st.DraftReleaseId != 0 && isSafeHttpUrl(st.DraftUrl) {
		draftUrl = st.DraftUrl
	}
	latestUrl := ""
	if st.LatestTag != "" {
		if isSafeHttpUrl(st.LatestUrl) {
			latestUrl = st.LatestUrl
		} else {
			latestUrl = "https://github.com/" + owner + "/" + repo + "/releases/tag/" + st.LatestTag
		}
	}

	return wire.StoreOverview{
		Owner:             owner,
		Repo:              repo,
		HasToken:          tokenSource != wire.StoreTokenNone,
		TokenSource:       tokenSource,
		HasDraft:          st.DraftReleaseId != 0,
		HasLocalChanges:   st.LocalDirty,
		PendingUploads:    len(pending.UploadAssets),
		DraftReleaseId:    draftReleaseId,
		DraftTag:          st.DraftTag,
		DraftUrl:          draftUrl,
		LatestTag:         st.LatestTag,
		LatestUrl:         latestUrl,
		SyncedAt:          st.SyncedAt,
		ReleaseNotes:      releaseNotes,
		Diff:              diff,
		Changes:           changes,
		Index:             idxPtr,
		DraftVersionPaths: draftPaths,
		Push:              s.pushStatus(owner + "/" + repo),
	}, nil
}

func (s *Service) requireWriteContext(ctx context.Context, owner, repo string) (*db.StoreAdminDb, string, error) {
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		return nil, "", err
	}
	st, err := storeDb.LoadState(ctx)
	if err != nil {
		return nil, "", err
	}
	token, source := s.resolveToken(st, owner, repo)
	if source == wire.StoreTokenNone || token == "" {
		if len(st.SealedToken) > 0 {
			return nil, "", fault.StoreTokenRejected
		}
		return nil, "", fault.StoreTokenRequired
	}
	return storeDb, token, nil
}

func (s *Service) resolveToken(st db.StoreAdminState, owner, repo string) (string, wire.StoreTokenSource) {
	if len(st.SealedToken) > 0 && len(s.localKey) == account.KeySize {
		if tok, err := account.OpenStoreToken(s.localKey, owner+"/"+repo, st.SealedToken); err == nil && tok != "" {
			return tok, wire.StoreTokenDb
		}
		return "", wire.StoreTokenNone
	}
	if s.cfg.EnvToken != "" {
		return s.cfg.EnvToken, wire.StoreTokenEnv
	}
	return "", wire.StoreTokenNone
}

func decodeOptionalIndex(raw []byte) (*storeindex.Index, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	parsed, err := storeindex.DecodeYaml(raw)
	if errors.Is(err, storeindex.ErrLegacyFormatVersion) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func (s *Service) currentIndexOrEmpty(st db.StoreAdminState, owner, repo string) (storeindex.Index, error) {
	if len(st.IndexYaml) > 0 {
		parsed, err := storeindex.DecodeYaml(st.IndexYaml)
		if !errors.Is(err, storeindex.ErrLegacyFormatVersion) {
			return parsed, err
		}
	}
	return newEmptyIndex(owner, repo, storeindex.NextReleaseId(s.now(), nil)), nil
}

func (s *Service) repoLock(slug string) *repoMutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	lk := s.locks[slug]
	if lk == nil {
		lk = &repoMutex{}
		s.locks[slug] = lk
	}
	return lk
}

func (s *Service) openCreateDb(owner, repo string) (*db.StoreAdminDb, error) {
	return s.openCachedDb(owner, repo, true)
}

func (s *Service) openExistingDb(owner, repo string) (*db.StoreAdminDb, error) {
	return s.openCachedDb(owner, repo, false)
}

func (s *Service) openCachedDb(owner, repo string, create bool) (*db.StoreAdminDb, error) {
	slug := owner + "/" + repo
	s.mu.Lock()
	if existing := s.dbs[slug]; existing != nil {
		s.mu.Unlock()
		return existing, nil
	}
	s.mu.Unlock()

	var (
		opened *db.StoreAdminDb
		err    error
	)
	if create {
		opened, err = db.OpenStoreAdminDb(s.cfg.DataDir, owner, repo)
	} else {
		opened, err = db.OpenExistingStoreAdminDb(s.cfg.DataDir, owner, repo)
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if existing := s.dbs[slug]; existing != nil {
		s.mu.Unlock()
		_ = opened.Close()
		return existing, nil
	}
	s.dbs[slug] = opened
	s.mu.Unlock()
	return opened, nil
}

func toWireTokenCheck(res tokenAccess) wire.StoreTokenCheckResult {
	return wire.StoreTokenCheckResult{
		Ok:       res.Ok,
		CanWrite: res.CanWrite,
		Login:    res.Login,
		Error:    res.Error,
	}
}

func validateRepo(owner, repo string) error {
	if !wire.ValidRepoPart(owner) || !wire.ValidRepoPart(repo) {
		return fault.InvalidRequest
	}
	return nil
}

func splitRepoSlug(slug string) (string, string, error) {
	owner, repo, ok := strings.Cut(slug, "/")
	if !ok || !wire.ValidRepoPart(owner) || !wire.ValidRepoPart(repo) {
		return "", "", fmt.Errorf("storeadmin: invalid repository %q", slug)
	}
	return owner, repo, nil
}

func faultOrError(err error) string {
	if err == nil {
		return "none"
	}
	var code fault.Code
	if errors.As(err, &code) && code != "" {
		return string(code)
	}
	return rawlog.Error(err)
}

func isSafeHttpUrl(raw string) bool {
	return strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://")
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
