package gateway

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/httplog"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/publication"
	"allure-portal-hub/internal/store"
)

const (
	maxTokenBytes      = 4096
	maxReportNameBytes = 500
	maxCompletionBody  = 32 << 20
	defaultHistorySize = "10"
)

// publisher is the CI caller: the project its token publishes to and the token itself, which is
// forwarded to Storage unchanged.
type publisher struct {
	project model.Project
	token   string
}

type publishHandler func(w http.ResponseWriter, r *http.Request, p publisher)

// publish registers a CI endpoint that holds the publishing lock (lock returns its release) and
// requires a valid project token. Uploads pass unlocked and lock after staging their body.
func (g *Gateway) publish(mux *http.ServeMux, pattern string, lock func() func(), handle publishHandler) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		defer lock()()
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || len(token) > maxTokenBytes {
			httpjson.Error(w, http.StatusUnauthorized, "project token required")
			return
		}
		project, err := g.store.TokenProject(r.Context(), auth.Hash(token))
		if err != nil {
			httpjson.Error(w, http.StatusUnauthorized, "invalid or revoked project token")
			return
		}
		httplog.Add(r, "project", project.Slug)
		handle(w, r, publisher{project: project, token: token})
	})
}

// ownRun loads the {id} report and checks that it belongs to the publisher's project.
func (g *Gateway) ownRun(w http.ResponseWriter, r *http.Request, p publisher) (model.Run, bool) {
	id := r.PathValue("id")
	if !model.ValidID(id) {
		httpjson.Error(w, http.StatusNotFound, "unsupported publishing endpoint")
		return model.Run{}, false
	}
	run, err := g.store.Run(r.Context(), id)
	if err != nil || run.ProjectSlug != p.project.Slug {
		httpjson.Error(w, http.StatusNotFound, "report not found")
		return model.Run{}, false
	}
	return run, true
}

// ownDraft is ownRun for endpoints that only change drafts.
func (g *Gateway) ownDraft(w http.ResponseWriter, r *http.Request, p publisher) (model.Run, bool) {
	run, ok := g.ownRun(w, r, p)
	if ok && run.State != model.StateDraft {
		httpjson.Error(w, http.StatusConflict, "report is immutable")
		return run, false
	}
	return run, ok
}

// history proxies Allure history for the token's project; CI cannot read other projects.
func (g *Gateway) history(w http.ResponseWriter, r *http.Request, p publisher) {
	q := r.URL.Query()
	q.Set("repo", p.project.Slug)
	if b := q.Get("branch"); b != "" && !model.ValidBranch(b) {
		httpjson.Error(w, http.StatusBadRequest, "invalid branch")
		return
	}
	if q.Get("limit") == "" {
		q.Set("limit", defaultHistorySize)
	}
	res, err := g.storage.Request(r.Context(), http.MethodGet, "/api/history?"+q.Encode(), p.token, nil, 0)
	httpjson.Forward(w, res, err)
}

func (g *Gateway) createReport(w http.ResponseWriter, r *http.Request, p publisher) {
	var in struct {
		Repo   string `json:"repo"`
		Branch string `json:"branch"`
		ID     string `json:"reportUuid"`
		Name   string `json:"reportName"`
	}
	if !httpjson.Decode(w, r, &in, httpjson.MaxBody) {
		return
	}
	if in.ID == "" {
		in.ID = model.ID()
	}
	if !model.ValidID(in.ID) || !model.ValidBranch(in.Branch) || len(in.Name) > maxReportNameBytes {
		httpjson.Error(w, http.StatusBadRequest, "invalid report ID, branch, or name")
		return
	}
	ctx := r.Context()
	saved, err := g.store.Reserve(ctx, model.Run{ID: in.ID, ProjectSlug: p.project.Slug, Branch: in.Branch, Name: in.Name})
	if errors.Is(err, store.ErrConflict) {
		httpjson.Error(w, http.StatusConflict, "report UUID is already bound to another project or branch")
		return
	}
	if err != nil {
		slog.Error("reserve report", "error", err)
		httpjson.Error(w, http.StatusInternalServerError, "cannot record publication")
		return
	}
	if saved.State != model.StateDraft && saved.State != model.StateFailed {
		httpjson.Error(w, http.StatusConflict, "report is immutable")
		return
	}
	// The project slug, not the client's repo field, is the Storage repository.
	input := map[string]string{"repo": p.project.Slug, "branch": in.Branch, "reportUuid": in.ID, "reportName": in.Name}
	var out any
	status, err := g.storage.JSON(ctx, http.MethodPost, "/api/reports", p.token, input, &out)
	if err != nil {
		if stateErr := g.store.State(ctx, in.ID, model.StateFailed); stateErr != nil {
			slog.Error("record failed creation", "error", stateErr)
		}
		g.publication.RecordError(ctx, in.ID, publication.MsgDraftFailed)
		httpjson.StorageError(w, status, err)
		return
	}
	if err = g.store.State(ctx, in.ID, model.StateDraft); err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot record publication")
		return
	}
	if err = g.store.RunName(ctx, in.ID, in.Name); err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot record report name")
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

func (g *Gateway) updateReport(w http.ResponseWriter, r *http.Request, p publisher) {
	run, ok := g.ownDraft(w, r, p)
	if !ok {
		return
	}
	var in struct {
		Branch string `json:"branch"`
		Name   string `json:"name"`
	}
	if !httpjson.Decode(w, r, &in, httpjson.MaxBody) {
		return
	}
	if in.Branch != run.Branch {
		httpjson.Error(w, http.StatusConflict, "report branch cannot change")
		return
	}
	if len(in.Name) > maxReportNameBytes {
		httpjson.Error(w, http.StatusBadRequest, "report name exceeds 500 bytes")
		return
	}
	input := map[string]string{"repo": p.project.Slug, "branch": run.Branch, "name": in.Name}
	var out any
	status, err := g.storage.JSON(r.Context(), http.MethodPut, r.URL.Path, p.token, input, &out)
	if err != nil {
		httpjson.StorageError(w, status, err)
		return
	}
	if err = g.store.RunName(r.Context(), run.ID, in.Name); err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot record report name")
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

// saveMetadata is the hub's extension for CI facts that Allure's summary does not carry.
func (g *Gateway) saveMetadata(w http.ResponseWriter, r *http.Request, p publisher) {
	run, ok := g.ownRun(w, r, p)
	if !ok {
		return
	}
	var m model.Metadata
	if !httpjson.Decode(w, r, &m, httpjson.MaxBody) {
		return
	}
	if len(m.CommitSHA) > 128 || len(m.PRNumber) > 20 ||
		(m.TargetBranch != "" && !model.ValidBranch(m.TargetBranch)) ||
		model.ValidateURL(m.BuildURL) != nil || model.ValidateURL(m.PRURL) != nil {
		httpjson.Error(w, http.StatusBadRequest, "invalid CI metadata")
		return
	}
	if run.State != model.StateReady && run.State != model.StateDraft {
		httpjson.Error(w, http.StatusConflict, "report is immutable")
		return
	}
	if err := g.store.Summary(r.Context(), run.ID, run.Summary, m); err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot save CI metadata")
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"saved": true})
}

// completeReport records the completion payload before calling Storage, so reconciliation can
// finish it if the response is lost.
func (g *Gateway) completeReport(w http.ResponseWriter, r *http.Request, p publisher) {
	run, ok := g.ownRun(w, r, p)
	if !ok {
		return
	}
	if run.State == model.StateReady {
		httpjson.Write(w, http.StatusOK, map[string]bool{"completed": true})
		return
	}
	if run.State != model.StateDraft && run.State != model.StateCompleting {
		httpjson.Error(w, http.StatusConflict, "report is immutable")
		return
	}
	var input map[string]json.RawMessage
	if !httpjson.Decode(w, r, &input, maxCompletionBody) {
		return
	}
	if _, ok := input["historyPoint"]; !ok {
		httpjson.Error(w, http.StatusBadRequest, "historyPoint is required")
		return
	}
	payload, err := json.Marshal(input)
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "invalid completion payload")
		return
	}
	ctx := r.Context()
	if err = g.store.BeginCompletion(ctx, run.ID, payload); err != nil {
		if errors.Is(err, store.ErrConflict) {
			httpjson.Error(w, http.StatusConflict, "completion payload cannot change")
			return
		}
		httpjson.Error(w, http.StatusInternalServerError, "cannot record completion")
		return
	}
	status, err := g.publication.CompletePending(ctx, run.ID, p.token)
	if err != nil {
		g.publication.RecordError(ctx, run.ID, publication.MsgCompletionFailed)
		httpjson.StorageError(w, status, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"completed": true})
}

// deleteDraft lets CI discard its own unfinished report; completed reports need a project owner.
func (g *Gateway) deleteDraft(w http.ResponseWriter, r *http.Request, p publisher) {
	run, ok := g.ownRun(w, r, p)
	if !ok {
		return
	}
	if run.State != model.StateDraft && run.State != model.StateFailed {
		httpjson.Error(w, http.StatusForbidden, "only project owners can delete completed reports")
		return
	}
	if err := g.publication.DeleteRun(r.Context(), run); err != nil {
		httpjson.StorageError(w, 0, err)
		return
	}
	if err := g.store.State(r.Context(), run.ID, model.StateFailed); err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot record failed publication")
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"deleted": true})
}
