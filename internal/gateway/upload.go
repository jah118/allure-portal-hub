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
	g.upload(w, r, p, "")
}

func (g *Gateway) uploadReportFile(w http.ResponseWriter, r *http.Request, p publisher) {
	run, ok := g.ownDraft(w, r, p)
	if !ok {
		return
	}
	g.upload(w, r, p, run.ID)
}

// upload stages one file and forwards it to Storage. An empty id is a shared asset, whose content
// may never change once uploaded.
func (g *Gateway) upload(w http.ResponseWriter, r *http.Request, p publisher, id string) {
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
	}
	httpjson.Forward(w, res, nil)
}
