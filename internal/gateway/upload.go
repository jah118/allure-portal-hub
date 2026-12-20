package gateway

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"

	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/publication"
)

func (g *Gateway) uploadAsset(w http.ResponseWriter, r *http.Request, p publisher) {
	g.upload(w, r, p, false)
}

func (g *Gateway) uploadReportFile(w http.ResponseWriter, r *http.Request, p publisher) {
	g.upload(w, r, p, true)
}

// unlocked is the publish lock of the upload endpoints, which take the shared lock themselves
// once the body has arrived.
func unlocked() func() {
	return func() {
		// Nothing to release: upload takes and releases the shared lock itself.
	}
}

// upload stages one file and forwards it to Storage. A file that is not part of a draft is a
// shared asset, whose content may never change once uploaded.
func (g *Gateway) upload(w http.ResponseWriter, r *http.Request, p publisher, draft bool) {
	var success bool
	if m := g.publication.Metrics; m != nil {
		finish := m.BeginUpload(draft)
		defer func() { finish(success, r.ContentLength) }()
	}
	paths := r.URL.Query()["path"]
	if len(paths) != 1 || !validPath(paths[0]) {
		httpjson.Error(w, http.StatusBadRequest, "one safe relative path is required")
		return
	}
	file := paths[0]
	if r.ContentLength < 0 {
		httpjson.Error(w, http.StatusLengthRequired, "Content-Length is required")
		return
	}
	if r.ContentLength > g.config.MaxUploadBytes {
		httpjson.Error(w, http.StatusRequestEntityTooLarge, "file exceeds MAX_UPLOAD_BYTES")
		return
	}
	if draft {
		// Refuse before reading the body; the check is repeated under the lock below.
		if _, ok := g.ownDraft(w, r, p); !ok {
			return
		}
	}
	// Spool to disk to verify the full body and shared-asset digest before any upstream write.
	f, err := os.CreateTemp(g.config.DataDir, "upload-*")
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot stage upload")
		return
	}
	defer func() {
		// Close first: Windows cannot remove an open file. Leftovers are deleted at the next start.
		if err := errors.Join(f.Close(), os.Remove(f.Name())); err != nil {
			slog.Warn("remove staged upload", "file", f.Name(), "error", err)
		}
	}()
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, digest), http.MaxBytesReader(w, r.Body, g.config.MaxUploadBytes))
	if err != nil || n != r.ContentLength {
		httpjson.Error(w, http.StatusBadRequest, "incomplete or oversized upload")
		return
	}
	ctx := r.Context()
	// The body arrived without the publishing lock, so a slow client cannot stall completion,
	// deletion or management. Check again under the lock: the token may have been revoked or the
	// draft completed meanwhile.
	defer g.publication.Shared()()
	if _, err = g.authorize(ctx, p.token); err != nil {
		httpjson.Error(w, http.StatusUnauthorized, "invalid or revoked project token")
		return
	}
	id := ""
	if draft {
		run, ok := g.ownDraft(w, r, p)
		if !ok {
			return
		}
		id = run.ID
	}
	if id == "" {
		if err = g.store.ReserveAsset(ctx, file, fmt.Sprintf("%x", digest.Sum(nil))); err != nil {
			httpjson.Error(w, http.StatusConflict, "shared asset already has different content")
			return
		}
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot read staged upload")
		return
	}
	res, err := g.storage.Request(ctx, http.MethodPut, r.URL.Path+"?path="+url.QueryEscape(file), p.token, io.LimitReader(f, n), n)
	if id == "" {
		success = err == nil && res.StatusCode >= 200 && res.StatusCode < 300
		httpjson.Forward(w, res, err)
		return
	}
	if err != nil || res.StatusCode >= 400 {
		g.publication.RecordError(ctx, id, publication.MsgUploadFailed)
		httpjson.Forward(w, res, err)
		return
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if strings.HasSuffix(file, "summary.json") {
			if _, err := f.Seek(0, io.SeekStart); err == nil {
				g.readSummary(ctx, id, io.LimitReader(f, maxSummaryBytes))
			}
		}
		if err = g.store.Touch(ctx, id); err != nil {
			res.Body.Close() // response discarded; its close error changes nothing
			httpjson.Error(w, http.StatusInternalServerError, "cannot record upload")
			return
		}
		success = true
	}
	httpjson.Forward(w, res, nil)
}
