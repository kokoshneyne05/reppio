// Package app assembles the server: storage, the session registry, the
// library and the HTTP API, and runs their common life cycle.
package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/hyperion-cs/appleseum/applekit"
	appleartwork "github.com/hyperion-cs/appleseum/applekit/artwork"
	"github.com/hyperion-cs/appleseum/applekit/hosting"

	"appleseum/backend/internal/account"
	"appleseum/backend/internal/api"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/debuglog"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/product"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/session"
	"appleseum/backend/internal/storeadmin"
	"appleseum/backend/internal/storeclient"
	"appleseum/backend/internal/updatecheck"
)

type Config struct {
	DataDir string
	// DebugLogDir holds the debug journal; the default is logs inside DataDir.
	DebugLogDir   string
	Admin         bool
	StoreAdmin    bool
	Debug         bool
	Ish           bool
	Public        bool
	SharedLibrary bool
	UrlPrefix     string
	// Web is the built interface; nil serves the API only.
	Web          fs.FS
	Hosts        []string
	Resolver     hosting.Resolver
	BonjourName  string
	RemoteHost   string
	HttpPort     string
	ManifestPort string

	// The rest replaces the outside world in tests.
	Apple                account.Apple
	Artwork              func(context.Context, string) ([]byte, error)
	ManifestLookup       func(context.Context, string) ([]net.IPAddr, error)
	StoreAdminGithubUrl    string
	StoreAdminHttpClient   *http.Client
	StoreAdminInspect      storeadmin.InspectIpaFunc
	LibraryInspectPortable library.PortableInspector
	StoreSources         []storeclient.StoreConfig
	StoreHttpClient      *http.Client
	StoreSyncInterval    time.Duration
	ShareIdleTimeout     time.Duration
	ShareSweepInterval   time.Duration
	UpdateDisabled       bool
	UpdateReleaseUrl     string
	UpdateCurrentVersion string
	UpdateHttpClient     *http.Client
}

// NormalizeUrlPrefix validates and normalizes a reverse-proxy URL path prefix.
func NormalizeUrlPrefix(raw string) (string, error) {
	return api.NormalizeUrlPrefix(raw)
}

// Validate rejects combinations of modes that cannot work together.
func (c Config) Validate() error {
	switch {
	case c.Ish && c.Public:
		return errors.New("--public is not supported in iSH")
	case c.Public && c.Debug:
		return errors.New("--public cannot be combined with --debug=web")
	case c.Public && c.StoreAdmin:
		return errors.New("--store-admin cannot be combined with --public")
	case c.SharedLibrary && !c.Public:
		return errors.New("--shared-library requires --public")
	case c.UrlPrefix != "" && !c.Public:
		return errors.New("--url-prefix requires --public")
	}
	if c.UrlPrefix != "" {
		if _, err := NormalizeUrlPrefix(c.UrlPrefix); err != nil {
			return fmt.Errorf("--url-prefix: %w", err)
		}
	}
	return nil
}

type App struct {
	cfg        Config
	lock       *flock.Flock
	db         *db.Db
	debug      *debuglog.Service
	lib        *library.Service
	registry   *session.Registry
	storeAdmin *storeadmin.Service
	store      *storeclient.Service
	api        *api.Server
	cancel     context.CancelFunc
	wg         sync.WaitGroup

	closeOnce sync.Once
	closeErr  error
}

func lockError(err error, ish bool) error {
	// iSH's realfs_flock returns raw -1 instead of mapping errno on EWOULDBLOCK,
	// which surfaces to Linux/386 processes as bare syscall.EPERM.
	if err == nil || (ish && errors.Is(err, syscall.EPERM) && !errors.As(err, new(*os.PathError))) {
		if ish {
			return errors.New("data directory is already in use (another Appleseum instance is running; in iSH it may have been started via the quick-launch shortcut)")
		}
		return errors.New("data directory is already in use")
	}
	return err
}

// New locks the data directory and starts everything but the listeners.
func New(cfg Config) (app *App, err error) {
	if err = cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.UrlPrefix != "" {
		cfg.UrlPrefix, _ = NormalizeUrlPrefix(cfg.UrlPrefix)
	}
	a := &App{cfg: cfg}
	// Whatever was opened before a failure is closed again.
	defer func() {
		if err != nil {
			a.release()
		}
	}()
	a.lock = flock.New(filepath.Join(cfg.DataDir, ".lock"))
	if locked, err := a.lock.TryLock(); err != nil || !locked {
		a.lock = nil
		return nil, lockError(err, cfg.Ish)
	}
	if a.db, err = db.Open(cfg.DataDir); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	// Shares belong to one run; drop what an interrupted shutdown left.
	if err = a.db.ClearShares(ctx); err != nil {
		return nil, err
	}
	logs := cfg.DebugLogDir
	if logs == "" {
		logs = filepath.Join(cfg.DataDir, "logs")
	}
	if a.debug, err = debuglog.New(debuglog.Config{Enabled: cfg.Debug, Directory: logs, Web: cfg.Web}); err != nil {
		return nil, err
	}
	artwork := cfg.Artwork
	if artwork == nil {
		artwork = appleartwork.NewClient(nil).Fetch
	}
	lib := library.New(a.db, artwork, a.debug.SystemError, cfg.Public)
	lib.InspectPortable = cfg.LibraryInspectPortable
	a.lib = lib
	limiter := new(api.Limiter)
	a.registry, err = session.New(a.trace(ctx), session.Config{
		Public: cfg.Public, SharedLibrary: cfg.SharedLibrary, Admin: cfg.Admin, StoreAdmin: cfg.StoreAdmin, Debug: cfg.Debug, Ish: cfg.Ish,
		Apple:      cfg.Apple,
		AllowLogin: func(login string) bool { return limiter.Allow(api.Login, "login:"+login) },
		Report:     a.debug.SystemError,
		Trace:      a.trace,
	}, a.db, lib)
	if err != nil {
		return nil, err
	}
	if cfg.StoreAdmin {
		if a.storeAdmin, err = storeadmin.New(storeadmin.Config{
			DataDir:    cfg.DataDir,
			LocalKey:   a.registry.LocalKey(),
			DefRepo:    os.Getenv("APPLESEUM_STORE_REPO"),
			EnvToken:   os.Getenv("APPLESEUM_STORE_TOKEN"),
			ApiBaseUrl: cfg.StoreAdminGithubUrl,
			HttpClient: cfg.StoreAdminHttpClient,
			InspectFn:  cfg.StoreAdminInspect,
		}); err != nil {
			return nil, err
		}
	}
	storeSources := cfg.StoreSources
	if a.storeAdmin != nil {
		if len(storeSources) == 0 {
			storeSources = []storeclient.StoreConfig{storeclient.DefSourceConfig()}
		} else {
			storeSources = append([]storeclient.StoreConfig(nil), storeSources...)
		}
		storeSources = append(storeSources, storeclient.StoreConfig{
			Id:            "local/draft",
			Name:          "Admin: draft",
			Draft:         true,
			LocalSnapshot: func(ctx context.Context) (storeclient.LocalSnapshot, error) {
				idx, iconsDir, syncedAt, rev, err := a.storeAdmin.DefSnapshot(ctx)
				return storeclient.LocalSnapshot{
					Index:    idx,
					IconsDir: iconsDir,
					SyncedAt: syncedAt,
					Revision: rev,
				}, err
			},
		})
	}
	a.store, err = storeclient.New(ctx, storeclient.Config{
		DataDir:       cfg.DataDir,
		Public:        cfg.Public,
		SharedLibrary: cfg.SharedLibrary,
		Stores:        storeSources,
		HttpClient:    cfg.StoreHttpClient,
		SyncInterval:  cfg.StoreSyncInterval,
		Report:        a.debug.SystemError,
	}, a.db, lib)
	if err != nil {
		return nil, err
	}
	updates := updatecheck.New(updatecheck.Config{
		Disabled:       cfg.UpdateDisabled,
		ReleaseUrl:     cfg.UpdateReleaseUrl,
		CurrentVersion: cfg.UpdateCurrentVersion,
		HttpClient:     cfg.UpdateHttpClient,
	})
	a.api = api.New(api.Config{
		Public: cfg.Public, Admin: cfg.Admin, StoreAdmin: cfg.StoreAdmin, UrlPrefix: cfg.UrlPrefix, StoreAdminService: a.storeAdmin, StoreClient: a.store, UpdateChecker: updates, Web: cfg.Web, Lookup: cfg.ManifestLookup, Report: a.debug.SystemError,
		Install: hosting.Config{
			Ish: cfg.Ish, Public: cfg.Public, LocalHosts: cfg.Hosts,
			Resolver: cfg.Resolver, BonjourName: cfg.BonjourName, RemoteHost: cfg.RemoteHost,
			HttpPort:     cmp.Or(cfg.HttpPort, product.DefHttpPort),
			ManifestPort: cmp.Or(cfg.ManifestPort, product.DefManifestPort),
		},
	}, a.registry, a.db, lib, a.debug, limiter)
	rawlog.Watch(ctx, func() {
		stats := a.db.Stats()
		rawlog.Log("sqlite open=%d in_use=%d idle=%d wait_count=%d wait_duration=%s max_open=%d", stats.OpenConnections, stats.InUse, stats.Idle, stats.WaitCount, stats.WaitDuration, stats.MaxOpenConnections)
	})
	if cfg.Public {
		a.wg.Go(func() { a.api.RunShareSweeper(ctx, cfg.ShareIdleTimeout, cfg.ShareSweepInterval) })
	}
	return a, nil
}

// trace attaches diagnostics of Apple requests to a context: captured
// exchanges for the debug journal, or request lines for the raw log.
func (a *App) trace(ctx context.Context) context.Context {
	switch {
	case a.cfg.Debug:
		return a.debug.Context(ctx)
	case rawlog.Enabled():
		return rawlog.Trace(applekit.WithRequestMetadataObserver(ctx, a.debug.ObserveApple))
	}
	return ctx
}

func (a *App) Handler() http.Handler { return a.api.Handler() }

// Distribution serves installation manifests and shared files over HTTPS.
func (a *App) Distribution() http.Handler { return a.api.Distribution() }

// ServicePassword is the startup password of the service account in public mode.
func (a *App) ServicePassword() string { return a.registry.ServicePassword() }

func (a *App) DebugListener(server *http.Server, listener net.Listener) net.Listener {
	return a.debug.Listener(server, listener)
}

func (a *App) HttpErrorLog() *log.Logger { return a.debug.HttpErrorLog() }

// IdleSince reports whether the server is currently idle and when the last HTTP activity ended.
func (a *App) IdleSince(ctx context.Context) (time.Time, bool) {
	inFlight, lastHttp := a.api.Activity()
	if inFlight > 0 || a.lib.Busy() || a.registry.Busy(ctx) || a.store.Busy(ctx) {
		return time.Time{}, false
	}
	return lastHttp, true
}

// BeginShutdown refuses new requests and cancels background work; requests
// already accepted keep their storage until Close.
func (a *App) BeginShutdown() {
	a.api.BeginShutdown()
	a.registry.BeginShutdown()
	if a.storeAdmin != nil {
		a.storeAdmin.BeginShutdown()
	}
}

// Close waits for accepted requests, stops every workspace and releases the data directory.
func (a *App) Close() error {
	a.closeOnce.Do(func() {
		a.BeginShutdown()
		a.api.Wait()
		a.closeErr = a.release()
	})
	return a.closeErr
}

func (a *App) release() error {
	var errs []error
	if a.registry != nil {
		a.registry.Close()
	}
	if a.store != nil {
		a.store.Close()
	}
	if a.storeAdmin != nil {
		errs = append(errs, a.storeAdmin.Close())
	}
	if a.cancel != nil {
		a.cancel()
	}
	a.wg.Wait()
	if a.db != nil {
		errs = append(errs, a.db.ClearShares(context.Background()), a.db.Close())
	}
	if a.debug != nil {
		a.debug.Close()
	}
	if a.lock != nil {
		errs = append(errs, a.lock.Unlock())
	}
	return errors.Join(errs...)
}
