package publication

import (
	"context"
	"errors"
	"net/http"
	"time"

	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

// Reconcile runs one pass of background repair: it syncs main branches, finishes pending completions,
// removes abandoned drafts and deleted projects, expires reports gone from Storage and prunes sessions.
// Each pass resumes where the previous one stopped, so one slow item cannot starve the rest.
func (s *Service) Reconcile(ctx context.Context) error {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	projects, err := s.Store.Projects(ctx)
	if err != nil {
		return err
	}
	runs, err := s.Store.ActiveRuns(ctx)
	if err != nil {
		return err
	}
	if s.Metrics != nil {
		s.Metrics.snapshot(len(projects), runs)
	}
	var work []func(context.Context) error
	for _, p := range projects {
		work = append(work, func(ctx context.Context) error { return s.syncMainBranch(ctx, p.Slug) })
	}
	for _, r := range runs {
		work = append(work, func(ctx context.Context) error { return s.reconcileRun(ctx, r) })
	}
	for _, p := range projects {
		if p.Deleting {
			work = append(work, func(ctx context.Context) error {
				defer s.Exclusive()()
				return s.Store.FinishProjectDelete(ctx, p.Slug)
			})
		}
	}
	work = append(work, s.Store.PruneSessions)

	var failures error
	for range work {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		next := s.reconcileNext % len(work)
		// Advance before network work so a timed-out item cannot starve the rest of the next pass.
		s.reconcileNext = (next + 1) % len(work)
		itemCtx, cancel := context.WithTimeout(ctx, s.itemTimeout)
		failures = errors.Join(failures, work[next](itemCtx))
		cancel()
	}
	return failures
}

func (s *Service) syncMainBranch(ctx context.Context, slug string) error {
	defer s.Exclusive()()
	current, err := s.Store.Project(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil || current.Deleting {
		return err
	}
	return s.Storage.MainBranch(ctx, current.Slug, current.DefaultBranch)
}

func (s *Service) reconcileRun(ctx context.Context, snapshot model.Run) error {
	exists := true
	if snapshot.State == model.StateReady {
		p, err := s.Store.Project(ctx, snapshot.ProjectSlug)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !p.Deleting {
			if exists, err = s.Storage.Probe(ctx, snapshot.ID); err != nil {
				return err
			}
			// A healthy report changes nothing, so it must not make uploads wait for the lock.
			if exists {
				return nil
			}
		}
	}
	// Network probes do not block publishing. Re-read under the upload/deletion lock before changing state.
	defer s.Exclusive()()
	r, err := s.Store.Run(ctx, snapshot.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.State == model.StateDeleted || r.State == model.StateExpired {
		return nil
	}
	p, err := s.Store.Project(ctx, r.ProjectSlug)
	if err != nil {
		return err
	}
	stale := time.Since(time.Unix(r.UpdatedAt, 0)) > s.draftTTL
	unfinished := r.State != model.StateReady && r.State != model.StateCompleting
	if p.Deleting || r.State == model.StateDeleting || (unfinished && stale) {
		return s.DeleteRun(ctx, r)
	}
	if r.State == model.StateCompleting {
		status, err := s.CompletePending(ctx, r, "")
		if err != nil && stale && (status == http.StatusNotFound || errors.Is(err, ErrMissingEntrypoint)) {
			return s.DeleteRun(ctx, r)
		}
		if err != nil {
			s.RecordError(ctx, r.ID, MsgCompletionFailed)
		}
		return err
	}
	if r.State == model.StateReady && !exists {
		return s.Store.State(ctx, r.ID, model.StateExpired)
	}
	return nil
}
