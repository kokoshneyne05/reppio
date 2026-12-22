package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/storeadmin"
	"appleseum/backend/internal/wire"
)

const (
	storeUploadTimeout      = 30 * time.Minute
	storeLibraryLimit       = 200
	maxAdminIconUploadBytes = 8_388_608
)

func storeAdminOut[Out any](a *Server, status int, op func(r *http.Request, v visit) (Out, error)) endpoint {
	return out(status, func(r *http.Request, v visit) (Out, error) {
		var zero Out
		if a.storeAdmin == nil {
			return zero, fault.NotFound
		}
		return op(r, v)
	})
}

func storeAdminIn[In validated, Out any](a *Server, status int, op func(r *http.Request, v visit, input In) (Out, error)) endpoint {
	return in(status, func(r *http.Request, v visit, input In) (Out, error) {
		var zero Out
		if a.storeAdmin == nil {
			return zero, fault.NotFound
		}
		return op(r, v, input)
	})
}

func storeAdminRepoOut[Out any](a *Server, status int, op func(r *http.Request, v visit, owner, repo string) (Out, error)) endpoint {
	return storeAdminOut(a, status, func(r *http.Request, v visit) (Out, error) {
		var zero Out
		owner, repo, err := storeRepoPath(r)
		if err != nil {
			return zero, err
		}
		return op(r, v, owner, repo)
	})
}

func storeAdminRepoIn[In validated, Out any](a *Server, status int, op func(r *http.Request, v visit, owner, repo string, input In) (Out, error)) endpoint {
	return storeAdminIn(a, status, func(r *http.Request, v visit, input In) (Out, error) {
		var zero Out
		owner, repo, err := storeRepoPath(r)
		if err != nil {
			return zero, err
		}
		return op(r, v, owner, repo, input)
	})
}

func storeAdminRepoRaw(a *Server, op func(w http.ResponseWriter, r *http.Request, v visit, owner, repo string) error, request any, responses ...any) endpoint {
	return raw(func(w http.ResponseWriter, r *http.Request, v visit) error {
		if a.storeAdmin == nil {
			return fault.NotFound
		}
		owner, repo, err := storeRepoPath(r)
		if err != nil {
			return err
		}
		return op(w, r, v, owner, repo)
	}, request, responses...)
}

func (a *Server) storeAdminLibrary(r *http.Request, v visit) (wire.LibraryPage, error) {
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	items, err := a.db.ReadyPackages(r.Context(), v.actor.Scope(), search, storeLibraryLimit)
	if err != nil {
		return wire.LibraryPage{}, err
	}
	for i := range items {
		items[i].Icon = a.iconUrl(items[i].Icon)
	}
	return wire.LibraryPage{
		Total: int64(len(items)),
		Items: items,
	}, nil
}

func (a *Server) storeAdminList(r *http.Request, _ visit) (wire.StoreList, error) {
	return a.storeAdmin.ListStores(r.Context())
}

func (a *Server) storeAdminAddStore(r *http.Request, _ visit, input wire.StoreRepoRef) (wire.StoreOverview, error) {
	return a.storeAdmin.AddStore(r.Context(), input.Owner, input.Repo)
}

func (a *Server) storeAdminRemoveStore(_ *http.Request, _ visit, owner, repo string) (none, error) {
	return none{}, a.storeAdmin.RemoveStore(owner, repo)
}

func (a *Server) storeAdminOverview(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	return a.storeAdmin.Overview(r.Context(), owner, repo)
}

func (a *Server) storeAdminSetToken(r *http.Request, _ visit, owner, repo string, input wire.StoreTokenRequest) (wire.StoreTokenCheckResult, error) {
	return a.storeAdmin.SetToken(r.Context(), owner, repo, input.Token)
}

func (a *Server) storeAdminDeleteToken(r *http.Request, _ visit, owner, repo string) (none, error) {
	return none{}, a.storeAdmin.DeleteToken(r.Context(), owner, repo)
}

func (a *Server) storeAdminCheckToken(r *http.Request, _ visit, owner, repo string) (wire.StoreTokenCheckResult, error) {
	return a.storeAdmin.CheckToken(r.Context(), owner, repo)
}

func (a *Server) storeAdminSync(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	return a.storeAdmin.Sync(r.Context(), owner, repo)
}

func (a *Server) storeAdminIcon(w http.ResponseWriter, r *http.Request, _ visit, owner, repo string) error {
	name := r.PathValue("name")
	if !wire.ValidIconName(name) {
		return fault.NotFound
	}
	raw, err := a.storeAdmin.IconBytes(owner, repo, name)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age="+yearSeconds+", immutable")
	_, _ = w.Write(raw)
	return nil
}

func (a *Server) storeAdminCheckLibrary(r *http.Request, v visit, owner, repo string) (wire.StoreCheckResult, error) {
	defer a.library.LockFilesRead()()
	path, err := a.resolveLibraryIpaPath(r, v.actor.Scope(), r.PathValue("id"))
	if err != nil {
		return wire.StoreCheckResult{}, err
	}
	return a.storeAdmin.CheckIpa(r.Context(), owner, repo, path, queryBool(r, "allowSameVersion"))
}

func (a *Server) storeAdminAddLibrary(w http.ResponseWriter, r *http.Request, v visit, owner, repo string) error {
	opts, err := decode[wire.StoreAddOptions](w, r)
	if err == nil {
		err = opts.Validate()
	}
	if err != nil {
		return err
	}
	defer a.library.LockFilesRead()()
	path, err := a.resolveLibraryIpaPath(r, v.actor.Scope(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return a.runStoreAdd(w, r, owner, repo, path, opts)
}

func (a *Server) storeAdminCheckUpload(w http.ResponseWriter, r *http.Request, _ visit, owner, repo string) error {
	tmpPath, err := a.receiveStoreUpload(w, r)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	res, err := a.storeAdmin.CheckIpa(r.Context(), owner, repo, tmpPath, queryBool(r, "allowSameVersion"))
	if err != nil {
		return err
	}
	writeJson(w, http.StatusOK, res)
	return nil
}

func (a *Server) storeAdminAddUpload(w http.ResponseWriter, r *http.Request, _ visit, owner, repo string) error {
	opts := wire.StoreAddOptions{
		ProductId:        strings.TrimSpace(r.URL.Query().Get("productId")),
		Country:          strings.TrimSpace(r.URL.Query().Get("country")),
		CategoryIds:      splitQueryCsv(r, "categoryIds"),
		TagIds:           splitQueryCsv(r, "tagIds"),
		AllowSameVersion: queryBool(r, "allowSameVersion"),
	}
	if err := opts.Validate(); err != nil {
		return err
	}
	tmpPath, err := a.receiveStoreUpload(w, r)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	return a.runStoreAdd(w, r, owner, repo, tmpPath, opts)
}

func (a *Server) runStoreAdd(w http.ResponseWriter, r *http.Request, owner, repo, ipaPath string, opts wire.StoreAddOptions) error {
	return runStoreStream(w, r, wire.StoreAddPreparing, func(emit func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
		return a.storeAdmin.AddIpaWithProgress(r.Context(), owner, repo, ipaPath, opts, emit)
	})
}

func (a *Server) storeAdminPushDraft(w http.ResponseWriter, r *http.Request, _ visit, owner, repo string) error {
	return runStoreStream(w, r, wire.StoreAddSyncing, func(emit func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
		return a.storeAdmin.StartPush(r.Context(), owner, repo, emit)
	})
}

func (a *Server) storeAdminWatchPush(w http.ResponseWriter, r *http.Request, _ visit, owner, repo string) error {
	return runStoreStream(w, r, wire.StoreAddSyncing, func(emit func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
		return a.storeAdmin.WatchPush(r.Context(), owner, repo, emit)
	})
}

func runStoreStream(w http.ResponseWriter, r *http.Request, initialStage wire.StoreAddStage, fn func(emit func(wire.StoreAddEvent)) (wire.StoreOverview, error)) error {
	stream := &storeAddStream{
		w:         w,
		enabled:   r.Header.Get("Accept") == eventStream,
		lastStage: initialStage,
	}
	if stream.enabled {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	}
	ov, err := fn(stream.emit)
	switch {
	case r.Context().Err() != nil:
	case err != nil && stream.started:
		stream.send(wire.StoreAddEvent{Stage: stream.lastStage, Progress: stream.lastProgress, Error: fault.Of(err)})
	case err != nil:
		return err
	case stream.enabled:
		stream.send(wire.StoreAddEvent{Stage: wire.StoreAddDone, Progress: 100, Overview: &ov})
	default:
		writeJson(w, http.StatusOK, ov)
	}
	return nil
}

type storeAddStream struct {
	w            http.ResponseWriter
	enabled      bool
	started      bool
	failed       bool
	lastStage    wire.StoreAddStage
	lastProgress int
}

func (s *storeAddStream) emit(ev wire.StoreAddEvent) {
	if !s.enabled || s.failed {
		return
	}
	if ev.Stage == wire.StoreAddUploading {
		ev.Progress = min(99, max(0, ev.Progress))
	} else {
		ev.Progress = 0
	}
	s.lastStage = ev.Stage
	s.lastProgress = ev.Progress
	s.send(ev)
}

func (s *storeAddStream) send(event wire.StoreAddEvent) {
	if s.failed {
		return
	}
	if !s.started {
		s.started = true
		header := s.w.Header()
		header.Set("Content-Type", eventStream+"; charset=utf-8")
		header.Set("Cache-Control", "no-store")
		header.Set("X-Accel-Buffering", "no")
	}
	if json.NewEncoder(s.w).Encode(event) != nil || http.NewResponseController(s.w).Flush() != nil {
		s.failed = true
	}
}

func (a *Server) storeAdminRemoveVersion(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	bundleId := r.PathValue("bundleId")
	cdHash := r.PathValue("cdHash")
	if bundleId == "" || !wire.Text(bundleId, wire.MaxBundleIdLength) || !wire.ValidCdHash(cdHash) {
		return wire.StoreOverview{}, fault.InvalidRequest
	}
	return a.storeAdmin.RemoveVersion(r.Context(), owner, repo, bundleId, cdHash)
}

func (a *Server) storeAdminUploadIcon(r *http.Request, _ visit, owner, repo string) (wire.StoreIconUploadResult, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxAdminIconUploadBytes+1))
	if err != nil {
		return wire.StoreIconUploadResult{}, fault.InvalidRequest
	}
	if len(raw) > maxAdminIconUploadBytes {
		return wire.StoreIconUploadResult{}, fault.ImportTooLarge
	}
	return a.storeAdmin.UploadIcon(owner, repo, raw)
}

func (a *Server) storeAdminSaveCategory(r *http.Request, _ visit, owner, repo string, input wire.StoreCategorySaveRequest) (wire.StoreOverview, error) {
	return a.storeAdmin.SaveCategory(r.Context(), owner, repo, input)
}

func (a *Server) storeAdminDeleteCategory(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	catId := strings.ToLower(strings.TrimSpace(r.PathValue("id")))
	if !wire.ValidCategoryId(catId) {
		return wire.StoreOverview{}, fault.InvalidRequest
	}
	return a.storeAdmin.DeleteCategory(r.Context(), owner, repo, catId)
}

func (a *Server) storeAdminSaveProduct(r *http.Request, _ visit, owner, repo string, input wire.StoreProductSaveRequest) (wire.StoreOverview, error) {
	return a.storeAdmin.SaveProduct(r.Context(), owner, repo, input)
}

func (a *Server) storeAdminDeleteProduct(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	prodId := r.PathValue("id")
	if !wire.ValidProductId(prodId) {
		return wire.StoreOverview{}, fault.InvalidRequest
	}
	return a.storeAdmin.DeleteProduct(r.Context(), owner, repo, prodId)
}

func (a *Server) storeAdminSaveTag(r *http.Request, _ visit, owner, repo string, input wire.StoreTagSaveRequest) (wire.StoreOverview, error) {
	return a.storeAdmin.SaveTag(r.Context(), owner, repo, input)
}

func (a *Server) storeAdminDeleteTag(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	tagId := r.PathValue("id")
	if !wire.ValidTagId(tagId) {
		return wire.StoreOverview{}, fault.InvalidRequest
	}
	return a.storeAdmin.DeleteTag(r.Context(), owner, repo, tagId)
}

func (a *Server) storeAdminUpdateBundle(r *http.Request, _ visit, owner, repo string, input wire.StoreBundleUpdateRequest) (wire.StoreOverview, error) {
	bundleId := r.PathValue("bundleId")
	if bundleId == "" || !wire.Text(bundleId, wire.MaxBundleIdLength) {
		return wire.StoreOverview{}, fault.InvalidRequest
	}
	return a.storeAdmin.UpdateBundle(r.Context(), owner, repo, bundleId, input)
}

func (a *Server) storeAdminDeleteBundle(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	bundleId := r.PathValue("bundleId")
	if bundleId == "" || !wire.Text(bundleId, wire.MaxBundleIdLength) {
		return wire.StoreOverview{}, fault.InvalidRequest
	}
	return a.storeAdmin.DeleteBundle(r.Context(), owner, repo, bundleId)
}

func (a *Server) storeAdminDiscardDraft(r *http.Request, _ visit, owner, repo string) (wire.StoreOverview, error) {
	return a.storeAdmin.DiscardDraft(r.Context(), owner, repo)
}

func (a *Server) storeAdminPublish(r *http.Request, _ visit, owner, repo string) (wire.StorePublishResult, error) {
	return a.storeAdmin.Publish(r.Context(), owner, repo)
}

func (a *Server) resolveLibraryIpaPath(r *http.Request, scope db.Scope, id string) (string, error) {
	if !wire.Uuid(id) {
		return "", fault.NotFound
	}
	row, err := a.db.PackageDetailRecord(r.Context(), scope, id)
	if err != nil {
		return "", err
	}
	if row.Status != wire.Done {
		return "", fault.ActionUnavailable
	}
	path := a.db.PackageFilePath(id, row.BlobSha256)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", fault.MissingPackage
	}
	return path, nil
}

func storeRepoPath(r *http.Request) (string, string, error) {
	owner := r.PathValue("owner")
	repo := r.PathValue("repo")
	if !wire.ValidRepoPart(owner) || !wire.ValidRepoPart(repo) {
		return "", "", fault.InvalidRequest
	}
	return owner, repo, nil
}

func queryBool(r *http.Request, name string) bool {
	val := r.URL.Query().Get(name)
	return val == "1" || strings.EqualFold(val, "true")
}

func splitQueryCsv(r *http.Request, name string) []string {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (a *Server) receiveStoreUpload(w http.ResponseWriter, r *http.Request) (string, error) {
	end := rawlog.Begin("store-admin receive upload")
	defer end()

	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	name := filepath.Base(params["filename"])
	if err != nil || !strings.EqualFold(filepath.Ext(name), ".ipa") || !wire.Text(name, wire.MaxFilenameBytes) {
		rawlog.Log("store-admin receive upload error=%s", fault.InvalidIpa)
		return "", fault.InvalidIpa
	}
	if r.ContentLength > storeadmin.MaxAssetBytes {
		rawlog.Log("store-admin receive upload error=%s", fault.ImportTooLarge)
		return "", fault.ImportTooLarge
	}
	if r.ContentLength > 0 {
		unreserve, err := a.library.ReserveUpload(r.ContentLength)
		if err != nil {
			return "", err
		}
		defer unreserve()
	}

	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Time{})
	_ = controller.SetReadDeadline(time.Now().Add(storeUploadTimeout))
	defer controller.SetReadDeadline(time.Time{})

	uploadsDir := a.storeAdmin.UploadsDir()
	if err := os.MkdirAll(uploadsDir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(uploadsDir, "upload-*.ipa")
	if err != nil {
		return "", err
	}
	tmpPath := f.Name()
	keep := false
	closed := false
	defer func() {
		if !closed {
			_ = f.Close()
		}
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	written, err := io.Copy(f, http.MaxBytesReader(w, r.Body, storeadmin.MaxAssetBytes))
	rawlog.Log("store-admin receive upload bytes=%d content_length=%d error=%s", written, r.ContentLength, rawlog.Error(err))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return "", fault.ImportTooLarge
		}
		return "", fault.ImportFailed
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	closed = true
	keep = true
	return tmpPath, nil
}
