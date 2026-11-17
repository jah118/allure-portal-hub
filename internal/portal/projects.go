package portal

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

// Public project API.

func (p *Portal) listProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := p.store.Projects(r.Context())
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot list projects")
		return
	}
	visible := []model.Project{}
	for _, project := range projects {
		if !project.Deleting {
			visible = append(visible, project)
		}
	}
	httpjson.Write(w, http.StatusOK, visible)
}

// visibleProject hides projects being deleted from everyone except the people managing them.
func (p *Portal) visibleProject(r *http.Request) (model.Project, error) {
	project, err := p.store.Project(r.Context(), r.PathValue("slug"))
	if err != nil || (project.Deleting && !session(r).User.CanManage(project)) {
		return project, fail(http.StatusNotFound, "project not found")
	}
	return project, nil
}

func (p *Portal) getProject(w http.ResponseWriter, r *http.Request) {
	project, err := p.visibleProject(r)
	if err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, project)
}

func (p *Portal) listReports(w http.ResponseWriter, r *http.Request) {
	project, err := p.visibleProject(r)
	if err != nil {
		writeError(w, err)
		return
	}
	query := r.URL.Query()
	before, _ := strconv.ParseInt(query.Get("before"), 10, 64)
	runs, err := p.store.Runs(r.Context(), project.Slug, query.Get("branch"), before)
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot list reports")
		return
	}
	next, err := p.nextPage(r.Context(), project.Slug, query.Get("branch"), runs)
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot list reports")
		return
	}
	if next != 0 {
		// Clients follow the link instead of guessing from the page size.
		query.Set("before", strconv.FormatInt(next, 10))
		w.Header().Set("Link", "<"+r.URL.Path+"?"+query.Encode()+`>; rel="next"`)
	}
	httpjson.Write(w, http.StatusOK, runs)
}

func (p *Portal) getLatest(w http.ResponseWriter, r *http.Request) {
	reportURL, err := p.latestURL(r.Context(), r.PathValue("slug"), r.URL.Query().Get("branch"))
	if err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]string{"url": reportURL})
}

// Project management operations. Callers hold the publishing lock (see Portal.manage).

// managedProject loads a project the user may change.
func (p *Portal) managedProject(ctx context.Context, user model.User, slug string) (model.Project, error) {
	project, err := p.store.Project(ctx, slug)
	if err != nil {
		return project, fail(http.StatusNotFound, "project not found")
	}
	if !user.CanManage(project) {
		return project, fail(http.StatusForbidden, "project owner required")
	}
	return project, nil
}

// activeProject is managedProject for changes that a pending deletion would undo.
func (p *Portal) activeProject(ctx context.Context, user model.User, slug string) (model.Project, error) {
	project, err := p.managedProject(ctx, user, slug)
	if err == nil && project.Deleting {
		return project, fail(http.StatusConflict, "project is being deleted")
	}
	return project, err
}

// saveProject validates and stores submitted settings. Only administrators choose owners; a new
// project belongs to its creator and an existing one keeps its slug. On failure the returned project
// is the normalized submission, so forms can show it again.
func (p *Portal) saveProject(ctx context.Context, user model.User, current, submitted model.Project, create bool) (model.Project, error) {
	project := submitted
	owner := current.OwnerID
	if create {
		owner = user.ID
	} else {
		project.Slug = current.Slug
	}
	if !user.IsAdmin() || project.OwnerID == "" {
		project.OwnerID = owner
	}
	if create && project.DefaultBranch == "" {
		project.DefaultBranch = model.NewProject().DefaultBranch
	}
	if err := project.Validate(); err != nil {
		return project, fail(http.StatusBadRequest, err.Error())
	}
	if _, err := p.store.User(ctx, project.OwnerID); err != nil {
		return project, fail(http.StatusBadRequest, "owner not found")
	}
	if create {
		_, err := p.store.Project(ctx, project.Slug)
		if err == nil {
			return project, fail(http.StatusConflict, "project slug is already in use")
		}
		if !errors.Is(err, store.ErrNotFound) {
			return project, err
		}
	}
	if err := p.storage.MainBranch(ctx, project.Slug, project.DefaultBranch); err != nil {
		return project, storageFailed(err)
	}
	if err := p.store.SaveProject(ctx, project, create); err != nil {
		return project, fail(http.StatusConflict, "cannot save project")
	}
	// Answer with the stored row: it has the server's fields and none of the caller's read-only ones.
	return p.store.Project(ctx, project.Slug)
}

// removeProject revokes the project's tokens and hides it; reconciliation deletes its reports.
func (p *Portal) removeProject(ctx context.Context, user model.User, slug string) error {
	project, err := p.managedProject(ctx, user, slug)
	if err != nil {
		return err
	}
	if err = p.store.MarkProjectDeleting(ctx, project.Slug); err != nil {
		return fail(http.StatusInternalServerError, "cannot begin deletion")
	}
	return nil
}

func (p *Portal) removeReport(ctx context.Context, user model.User, slug, id string) error {
	project, err := p.activeProject(ctx, user, slug)
	if err != nil {
		return err
	}
	run, err := p.store.Run(ctx, id)
	if err != nil || run.ProjectSlug != project.Slug {
		return fail(http.StatusNotFound, "report not found")
	}
	if err = p.publication.DeleteRun(ctx, run); err != nil {
		return storageFailed(err)
	}
	return nil
}

func (p *Portal) removeBranch(ctx context.Context, user model.User, slug, branch string) error {
	project, err := p.activeProject(ctx, user, slug)
	if err != nil {
		return err
	}
	if !model.ValidBranch(branch) {
		return fail(http.StatusBadRequest, "branch required")
	}
	runs, err := p.store.ActiveRuns(ctx)
	if err != nil {
		return fail(http.StatusInternalServerError, "cannot list reports")
	}
	for _, run := range runs {
		if run.ProjectSlug != project.Slug || run.Branch != branch {
			continue
		}
		if err = p.publication.DeleteRun(ctx, run); err != nil {
			return storageFailed(err)
		}
	}
	return nil
}

// Admin project API.

func (p *Portal) createProject(w http.ResponseWriter, r *http.Request, user model.User) {
	submitted := model.NewProject()
	if !httpjson.Decode(w, r, &submitted, httpjson.MaxBody) {
		return
	}
	project, err := p.saveProject(r.Context(), user, model.Project{}, submitted, true)
	if err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, project)
}

// updateProject applies the fields present in the body; absent fields keep their values.
func (p *Portal) updateProject(w http.ResponseWriter, r *http.Request, user model.User) {
	current, err := p.managedProject(r.Context(), user, r.PathValue("slug"))
	if err != nil {
		writeError(w, err)
		return
	}
	submitted := current
	if !httpjson.Decode(w, r, &submitted, httpjson.MaxBody) {
		return
	}
	project, err := p.saveProject(r.Context(), user, current, submitted, false)
	if err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, project)
}

func (p *Portal) deleteProject(w http.ResponseWriter, r *http.Request, user model.User) {
	if err := p.removeProject(r.Context(), user, r.PathValue("slug")); err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusAccepted, map[string]string{"state": model.StateDeleting})
}

func (p *Portal) deleteReport(w http.ResponseWriter, r *http.Request, user model.User) {
	if err := p.removeReport(r.Context(), user, r.PathValue("slug"), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (p *Portal) deleteBranch(w http.ResponseWriter, r *http.Request, user model.User) {
	if err := p.removeBranch(r.Context(), user, r.PathValue("slug"), r.PathValue("branch")); err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"deleted": true})
}

// Project forms.

// projectForm overlays the settings form on project.
func projectForm(r *http.Request, project model.Project) model.Project {
	project.Name = r.PostFormValue("name")
	project.RepositoryURL = r.PostFormValue("repositoryUrl")
	project.BranchURLTemplate = r.PostFormValue("branchUrlTemplate")
	project.DefaultBranch = r.PostFormValue("defaultBranch")
	project.OwnerID = r.PostFormValue("ownerId")
	project.Enabled = r.PostFormValue("enabled") == "on"
	return project
}

func (p *Portal) createProjectForm(w http.ResponseWriter, r *http.Request, user model.User) {
	submitted := projectForm(r, model.NewProject())
	submitted.Slug = r.PostFormValue("slug")
	project, err := p.saveProject(r.Context(), user, model.Project{}, submitted, true)
	if err != nil {
		p.projectFormFailed(w, r, user, project, true, err)
		return
	}
	http.Redirect(w, r, "/admin/projects/"+project.Slug, http.StatusSeeOther)
}

// Open project creation (ANONYMOUS_PROJECTS): a visitor without an account gets a project owned by
// the first administrator and one publishing token. Later changes need an administrator.

func (p *Portal) openProjectPage(w http.ResponseWriter, r *http.Request) {
	if !p.config.AnonymousProjects {
		p.deny(w, r, http.StatusNotFound, "not found")
		return
	}
	if session(r).User.ID != "" {
		http.Redirect(w, r, "/admin/projects/new", http.StatusSeeOther)
		return
	}
	p.render(w, r, "edit", page{Title: "Create project", Project: model.NewProject(), CreateProject: true})
}

func (p *Portal) createOpenProjectForm(w http.ResponseWriter, r *http.Request) {
	if !p.config.AnonymousProjects {
		p.deny(w, r, http.StatusNotFound, "not found")
		return
	}
	// shortcut: borrows the sign-in limiter under a key no username can equal, so the whole instance
	// creates 5 open projects a minute; give it its own limiter if open creation gets busy.
	if !p.allowLogin(" open project", time.Now()) {
		w.Header().Set("Retry-After", "60")
		p.deny(w, r, http.StatusTooManyRequests, "too many new projects; retry in one minute")
		return
	}
	p.finishLogin()
	// Read the form before locking, so a slow visitor cannot stall publishing and management.
	submitted := projectForm(r, model.NewProject())
	submitted.Slug = r.PostFormValue("slug")
	submitted.OwnerID, submitted.Enabled, submitted.Anonymous = "", true, true
	defer p.publication.Exclusive()()
	ctx := r.Context()
	owner, err := p.store.FirstAdmin(ctx)
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot create project")
		return
	}
	project, err := p.saveProject(ctx, owner, model.Project{}, submitted, true)
	if err != nil {
		p.formFailed(w, r, err, "edit", page{Title: "Create project", Project: project, CreateProject: true})
		return
	}
	project, secret, _, err := p.issueToken(ctx, owner, project.Slug, "Initial token")
	if err != nil {
		p.deny(w, r, http.StatusBadGateway, "the project was created, but its token could not be issued; ask an administrator for a token")
		return
	}
	p.render(w, r, "token", page{Title: "Copy CI token", Project: project, Token: secret})
}

// adoptProjectForm claims an unclaimed project for the signed-in manager in one step; saving its
// settings does the same while keeping the chosen owner.
func (p *Portal) adoptProjectForm(w http.ResponseWriter, r *http.Request, user model.User) {
	project, err := p.activeProject(r.Context(), user, r.PathValue("slug"))
	if err == nil && !project.Anonymous {
		// Adoption never moves a project that already has a chosen owner.
		err = fail(http.StatusConflict, "project is already claimed")
	}
	if err == nil {
		if err = p.store.AdoptProject(r.Context(), project.Slug, user.ID); err != nil {
			err = fail(http.StatusInternalServerError, "cannot adopt project")
		}
	}
	if err != nil {
		p.formFailed(w, r, err, "", page{})
		return
	}
	http.Redirect(w, r, "/admin/projects/"+project.Slug, http.StatusSeeOther)
}

func (p *Portal) updateProjectForm(w http.ResponseWriter, r *http.Request, user model.User) {
	current, err := p.managedProject(r.Context(), user, r.PathValue("slug"))
	if err != nil {
		p.formFailed(w, r, err, "", page{})
		return
	}
	project, err := p.saveProject(r.Context(), user, current, projectForm(r, current), false)
	if err != nil {
		p.projectFormFailed(w, r, user, project, false, err)
		return
	}
	http.Redirect(w, r, "/admin/projects/"+project.Slug, http.StatusSeeOther)
}

// projectFormFailed shows the settings page again with the submitted project.
func (p *Portal) projectFormFailed(w http.ResponseWriter, r *http.Request, user model.User, project model.Project, create bool, err error) {
	data, loadErr := p.editData(r.Context(), user, project, create)
	if loadErr != nil {
		p.formFailed(w, r, err, "", page{})
		return
	}
	p.formFailed(w, r, err, "edit", data)
}

// projectActionFailed shows a project's settings page with the error from one of its actions.
func (p *Portal) projectActionFailed(w http.ResponseWriter, r *http.Request, user model.User, err error, tokenName string) {
	project, loadErr := p.managedProject(r.Context(), user, r.PathValue("slug"))
	if loadErr != nil {
		p.formFailed(w, r, err, "", page{})
		return
	}
	data, loadErr := p.editData(r.Context(), user, project, false)
	if loadErr != nil {
		p.formFailed(w, r, err, "", page{})
		return
	}
	data.TokenName = tokenName
	p.formFailed(w, r, err, "edit", data)
}

func (p *Portal) deleteProjectForm(w http.ResponseWriter, r *http.Request, user model.User) {
	if err := p.removeProject(r.Context(), user, r.PathValue("slug")); err != nil {
		p.projectActionFailed(w, r, user, err, "")
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (p *Portal) deleteReportForm(w http.ResponseWriter, r *http.Request, user model.User) {
	slug := r.PathValue("slug")
	if err := p.removeReport(r.Context(), user, slug, r.PathValue("id")); err != nil {
		p.projectActionFailed(w, r, user, err, "")
		return
	}
	query := url.Values{}
	query.Set("branch", r.PostFormValue("branch"))
	if before, err := strconv.ParseInt(r.PostFormValue("before"), 10, 64); err == nil && before > 0 {
		query.Set("before", strconv.FormatInt(before, 10))
	}
	http.Redirect(w, r, "/p/"+slug+"?"+query.Encode(), http.StatusSeeOther)
}

func (p *Portal) deleteBranchForm(w http.ResponseWriter, r *http.Request, user model.User) {
	slug := r.PathValue("slug")
	if err := p.removeBranch(r.Context(), user, slug, r.PostFormValue("branch")); err != nil {
		p.projectActionFailed(w, r, user, err, "")
		return
	}
	http.Redirect(w, r, "/p/"+slug, http.StatusSeeOther)
}
