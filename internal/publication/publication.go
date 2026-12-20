// Package publication owns report lifecycle changes shared by the CI gateway, the portal and the
// background reconciler: the publishing lock, completion, deletion and Storage's management credential.
package publication

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

// Messages shown on the project page when publication stalls.
const (
	MsgDraftFailed      = "Storage could not create the draft. Check CI and retry publication."
	MsgUploadFailed     = "Storage could not accept a report file. Check CI and retry the publisher."
	MsgCompletionFailed = "Storage has not confirmed completion. The hub retries automatically; check CI if this persists."
)

const managementTokenKey = "management_token"

// ErrMissingEntrypoint means Storage acknowledged completion but does not serve the report.
var ErrMissingEntrypoint = errors.New("completed report entrypoint is unavailable")

type Service struct {
	Store   *store.Store
	Storage *storage.Client
	Metrics *Metrics

	// Uploads hold the lock shared and may run concurrently; completion, revocation and deletion hold it
	// exclusively so they never race an upload.
	// shortcut: one portal process per database; add cross-process locks before running multiple replicas.
	mu sync.RWMutex

	itemTimeout   time.Duration
	draftTTL      time.Duration
	reconcileMu   sync.Mutex
	reconcileNext int
}

// New loads the stored Storage management token, minting one on first start.
func New(ctx context.Context, s *store.Store, up *storage.Client, itemTimeout, draftTTL time.Duration) (*Service, error) {
	svc := &Service{Store: s, Storage: up, itemTimeout: itemTimeout, draftTTL: draftTTL}
	token, err := s.Setting(ctx, managementTokenKey)
	if errors.Is(err, store.ErrNotFound) {
		return svc, svc.renewManagementToken(ctx)
	}
	if err != nil {
		return nil, err
	}
	up.ManagementToken = token
	return svc, nil
}

// Exclusive takes the publishing lock exclusively and returns its release: defer svc.Exclusive()().
func (s *Service) Exclusive() (unlock func()) {
	s.mu.Lock()
	return s.mu.Unlock
}

// Shared takes the publishing lock for an upload and returns its release.
func (s *Service) Shared() (unlock func()) {
	s.mu.RLock()
	return s.mu.RUnlock
}

// RecordError stores a publication problem for the project page. It is a no-op once the request is gone.
func (s *Service) RecordError(ctx context.Context, id, message string) {
	if ctx.Err() != nil {
		return
	}
	if err := s.Store.PublicationError(ctx, id, message); err != nil {
		slog.Error("record publication problem", "report", id, "error", err)
	}
}

// DeleteRun removes a report from Storage and the catalog. Callers hold the exclusive lock.
func (s *Service) DeleteRun(ctx context.Context, r model.Run) error {
	if err := s.Store.State(ctx, r.ID, model.StateDeleting); err != nil {
		return err
	}
	status, err := s.managementJSON(ctx, "/api/report/"+url.PathEscape(r.ID)+"/delete", map[string]string{})
	if err != nil && status != http.StatusNotFound {
		return err
	}
	return s.Store.State(ctx, r.ID, model.StateDeleted)
}

// CompletePending replays a stored completion with the CI token, or with the management token when token
// is empty, and marks the report ready once Storage serves it.
func (s *Service) CompletePending(ctx context.Context, run model.Run, token string) (int, error) {
	status, err := s.complete(ctx, run.ID, token)
	if s.Metrics != nil {
		s.Metrics.completion(run.CreatedAt, err)
	}
	return status, err
}

func (s *Service) complete(ctx context.Context, id, token string) (int, error) {
	payload, err := s.Store.Completion(ctx, id)
	if err != nil {
		return 0, err
	}
	var status int
	endpoint := "/api/reports/" + url.PathEscape(id) + "/complete"
	if token == "" {
		status, err = s.managementJSON(ctx, endpoint, payload)
	} else {
		status, err = s.Storage.JSON(ctx, http.MethodPost, endpoint, token, payload, nil)
	}
	if err != nil && status != http.StatusConflict {
		return status, err
	}
	// Upstream serves draft indexes too; only a successful completion or its immutable conflict proves completion.
	exists, err := s.Storage.Probe(ctx, id)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, ErrMissingEntrypoint
	}
	return 0, s.Store.FinishCompletion(ctx, id)
}

func (s *Service) renewManagementToken(ctx context.Context) error {
	token, err := s.Storage.MintToken(ctx)
	if err != nil {
		return err
	}
	if err = s.Store.SetSetting(ctx, managementTokenKey, token); err != nil {
		return err
	}
	s.Storage.ManagementToken = token
	return nil
}

// managementJSON posts with the management token, renewing it once if Storage rejects it.
// Callers hold the exclusive lock while the shared credential is replaced.
func (s *Service) managementJSON(ctx context.Context, path string, input any) (int, error) {
	status, err := s.Storage.JSON(ctx, http.MethodPost, path, s.Storage.ManagementToken, input, nil)
	if status != http.StatusUnauthorized {
		return status, err
	}
	if err = s.renewManagementToken(ctx); err != nil {
		return 0, err
	}
	return s.Storage.JSON(ctx, http.MethodPost, path, s.Storage.ManagementToken, input, nil)
}
