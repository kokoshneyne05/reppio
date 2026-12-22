package storeclient

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"
	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/wire"
)

const (
	downloadTimeout       = 30 * time.Minute
	downloadIdleTimeout   = 2 * time.Minute
	progressInterval      = 250 * time.Millisecond
	spaceCheckInterval    = 5 * time.Second
	storageRetryDelay     = 5 * time.Second
	downloadCopyBufferLen = 65_536
)

func (s *Service) work() {
	for {
		for s.downloadNext() {
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		}
	}
}

func (s *Service) downloadNext() bool {
	if s.ctx.Err() != nil {
		return false
	}
	queued, err := s.db.HasQueuedStoreDownloads(s.ctx)
	if err != nil || !queued {
		s.lib.StorageFailure(err)
		s.report("store_download_queue", err)
		return false
	}
	if err := s.lib.WaitStorage(s.ctx); err != nil {
		return false
	}
	job, claimed, err := s.db.ClaimStoreDownload(s.ctx)
	if err != nil || !claimed {
		s.lib.StorageFailure(err)
		s.report("store_download_claim", err)
		return false
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}

	ctx, cancel := context.WithTimeout(s.ctx, downloadTimeout)
	defer cancel()
	defer s.lib.Track(job.Id, cancel)()

	partial := filepath.Join(s.db.Directory(), "packages", job.Id+".partial")
	defer s.lib.RemoveTemporary(partial)

	finish := func(status wire.DownloadStatus, code fault.Code) bool {
		s.lib.RemoveTemporary(partial)
		err := s.db.FinishDownload(context.WithoutCancel(ctx), job.Id, status, code)
		s.lib.StorageFailure(err)
		s.report("store_download_complete", err)
		return err == nil
	}

	if canceling, e := s.db.Canceling(ctx, job.Id); e != nil || canceling {
		if e != nil {
			s.lib.StorageFailure(e)
			return finish(wire.Failed, fault.Of(e))
		}
		return finish(wire.Canceled, "")
	}

	release, err := s.lib.DownloadSlot(ctx, job.Owner)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return finish(wire.Failed, fault.DownloadTimeout)
		}
		if ctx.Err() != nil {
			return finish(wire.Canceled, "")
		}
		return finish(wire.Failed, fault.Of(err))
	}
	defer release()

	publishScope := db.Scope{Owner: job.Owner, Public: s.public, SharedLibrary: s.sharedLibrary}
	if handled, ok := s.tryCacheHit(ctx, publishScope, job, finish); handled {
		return ok
	}

	unreserve, err := s.lib.ReserveDownload(job.Total)
	if err != nil {
		if fault.Is(err, fault.StorageFull) {
			_ = s.db.RetryDownload(context.WithoutCancel(ctx), job.Id)
			time.AfterFunc(storageRetryDelay, s.Wake)
			return false
		}
		return finish(wire.Failed, fault.Of(err))
	}
	defer unreserve()

	progress := s.lib.Progress(job.Id)
	size, gotSha, err := s.downloadIpaFile(ctx, partial, job.Url, job.Sha256, job.Total, progress)
	if err != nil {
		s.lib.StorageFailure(err)
		s.report("store_ipa_download", err)
		if fault.Of(err) == fault.StorageFull {
			_ = s.db.RetryDownload(context.WithoutCancel(ctx), job.Id)
			time.AfterFunc(storageRetryDelay, s.Wake)
			return false
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || fault.Is(err, fault.DownloadTimeout) {
			return finish(wire.Failed, fault.DownloadTimeout)
		}
		if ctx.Err() != nil {
			return finish(wire.Canceled, "")
		}
		var code fault.Code
		if errors.As(err, &code) {
			return finish(wire.Failed, code)
		}
		return finish(wire.Failed, fault.DownloadFailed)
	}

	progress(applekit.DownloadProgress{Stage: "preparing"})
	meta, err := ipa.Inspect(partial)
	if err != nil {
		s.report("store_ipa_inspect", err)
		code := fault.InvalidPackage
		if fault.Of(err) == fault.StorageFull {
			code = fault.StorageFull
		}
		return finish(wire.Failed, code)
	}
	changed, repackErr := ipa.RepackIpa(ctx, partial, partial, ipa.RepackOptions{NormalizeZip: true})
	if repackErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return finish(wire.Failed, fault.DownloadTimeout)
		}
		if ctx.Err() != nil {
			return finish(wire.Canceled, "")
		}
		s.lib.StorageFailure(repackErr)
		s.report("store_ipa_normalize", repackErr)
		code := fault.InvalidPackage
		if fault.Of(repackErr) == fault.StorageFull {
			code = fault.StorageFull
		}
		return finish(wire.Failed, code)
	}
	if changed || gotSha == "" {
		var hashErr error
		gotSha, size, hashErr = library.HashFile(partial)
		if hashErr != nil {
			s.lib.StorageFailure(hashErr)
			s.report("store_ipa_hash", hashErr)
			return finish(wire.Failed, fault.Of(hashErr))
		}
	}

	inspected, cacheTrusted, inspErr := s.lib.InspectTrustedPortable(partial)
	if inspErr == nil {
		meta = inspected.Metadata
		job.CdHash = cmp.Or(job.CdHash, inspected.CodeSign.CdHash)
	}

	s.saveStoreIcon(ctx, job, partial)

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return finish(wire.Failed, fault.DownloadTimeout)
	}
	if ctx.Err() != nil {
		return finish(wire.Canceled, "")
	}

	switch err = s.db.PublishStoreDownload(context.WithoutCancel(ctx), publishScope, partial, meta, job, size, gotSha, cacheTrusted); {
	case err == nil:
		return true
	case fault.Is(err, fault.Canceled):
		return finish(wire.Canceled, "")
	}
	s.lib.StorageFailure(err)
	s.report("store_download_publish", err)
	return finish(wire.Failed, fault.Of(err))
}

func (s *Service) saveStoreIcon(ctx context.Context, job db.StoreJob, ipaPath string) {
	if job.IconPath != "" {
		if iconRaw, readErr := os.ReadFile(job.IconPath); readErr == nil {
			s.lib.Icons.FromBytes(ctx, job.Owner, job.AppId, iconRaw, "")
			return
		}
	}
	s.lib.Icons.FromIpa(ctx, job.Owner, job.AppId, ipaPath)
}

func blobFileMatches(path string, size int64) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == size
}

func (s *Service) tryCacheHit(ctx context.Context, scope db.Scope, job db.StoreJob, finish func(wire.DownloadStatus, fault.Code) bool) (bool, bool) {
	var hit db.CachedBlob
	var cacheTrusted bool
	var blobPath string

	unlock := s.lib.LockFilesRead()
	if job.Sha256 != "" {
		if candidate, ok, err := s.db.LookupBlobBySha256(ctx, job.Sha256); err == nil && ok && (job.Total == 0 || candidate.Size == job.Total) {
			p := s.db.BlobPath(candidate.BlobSha256)
			if blobFileMatches(p, candidate.Size) {
				if candidate.Trusted {
					hit, cacheTrusted, blobPath = candidate, true, p
				} else if inspected, trusted, inspErr := s.lib.InspectTrustedPortable(p); inspErr == nil && !inspected.NeedsZipNormalization {
					hit, cacheTrusted, blobPath = candidate, trusted, p
				}
			}
		}
	}
	if blobPath == "" && job.Bundle != "" && job.CdHash != "" {
		if candidate, ok, err := s.db.LookupTrustedBlobByCdHash(ctx, job.Bundle, job.CdHash); err == nil && ok {
			p := s.db.BlobPath(candidate.BlobSha256)
			if blobFileMatches(p, candidate.Size) {
				hit, cacheTrusted, blobPath = candidate, true, p
			}
		}
	}
	unlock()

	if blobPath == "" {
		return false, false
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true, finish(wire.Failed, fault.DownloadTimeout)
	}
	if ctx.Err() != nil {
		return true, finish(wire.Canceled, "")
	}
	switch err := s.db.PublishStoreCacheHit(context.WithoutCancel(ctx), scope, job, hit, cacheTrusted); {
	case err == nil:
		s.saveStoreIcon(ctx, job, blobPath)
		return true, true
	case fault.Is(err, fault.Canceled):
		return true, finish(wire.Canceled, "")
	case fault.Is(err, fault.MissingPackage):
		return false, false
	default:
		s.lib.StorageFailure(err)
		s.report("store_download_publish", err)
		return true, finish(wire.Failed, fault.Of(err))
	}
}

func (s *Service) downloadIpaFile(ctx context.Context, dstPath, rawUrl, expectedSha256 string, expectedTotal int64, progress func(applekit.DownloadProgress)) (int64, string, error) {
	reqCtx, cancelReq := context.WithCancel(ctx)
	defer cancelReq()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawUrl, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", storeUserAgent)

	resp, err := s.http.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("storeclient: download %s returned %d", rawUrl, resp.StatusCode)
	}
	total := expectedTotal
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	if total > library.MaxTransferBytes {
		return 0, "", fault.FileTooLarge
	}

	file, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()

	hasher := sha256.New()
	buf := make([]byte, downloadCopyBufferLen)
	var received int64
	lastProgress := time.Now()
	lastSpace := time.Now()

	var idleTimedOut atomic.Bool
	idleTimer := time.AfterFunc(downloadIdleTimeout, func() {
		idleTimedOut.Store(true)
		cancelReq()
		_ = resp.Body.Close()
	})
	defer idleTimer.Stop()

	for {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		idleTimer.Reset(downloadIdleTimeout)
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			received += int64(n)
			if received > library.MaxTransferBytes {
				return 0, "", fault.FileTooLarge
			}
			if _, wErr := file.Write(buf[:n]); wErr != nil {
				return 0, "", wErr
			}
			_, _ = hasher.Write(buf[:n])
			now := time.Now()
			if now.Sub(lastSpace) >= spaceCheckInterval {
				if err := s.lib.CheckStorage(); err != nil {
					return 0, "", err
				}
				lastSpace = now
			}
			if now.Sub(lastProgress) >= progressInterval {
				progress(applekit.DownloadProgress{Received: received, Total: total, Stage: "downloading"})
				lastProgress = now
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			if idleTimedOut.Load() {
				return 0, "", fault.DownloadTimeout
			}
			return 0, "", readErr
		}
	}

	if err := file.Close(); err != nil {
		return 0, "", err
	}
	gotSha := hex.EncodeToString(hasher.Sum(nil))
	if expectedSha256 != "" && !strings.EqualFold(gotSha, expectedSha256) {
		return 0, "", fmt.Errorf("storeclient: ipa sha256 mismatch: got %s want %s", gotSha, expectedSha256)
	}
	progress(applekit.DownloadProgress{Received: received, Total: received, Stage: "downloading"})
	return received, gotSha, nil
}
