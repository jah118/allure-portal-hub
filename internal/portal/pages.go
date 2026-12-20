package portal

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

func (p *Portal) homePage(w http.ResponseWriter, r *http.Request) {
	projects, err := p.store.Projects(r.Context())
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot list projects")
		return
	}
	q := r.URL.Query().Get("q")
	var cards []projectCard
	for _, project := range projects {
		if project.Deleting || !strings.Contains(strings.ToLower(project.Name+" "+project.Slug), strings.ToLower(q)) {
			continue
		}
		card := projectCard{Project: project}
		if run, err := p.store.Latest(r.Context(), project.Slug, project.DefaultBranch); err == nil {
			card.Latest = &run
		}
		cards = append(cards, card)
	}
	p.render(w, r, "home", page{Title: "Projects", Projects: cards, Query: q})
}

func (p *Portal) projectPage(w http.ResponseWriter, r *http.Request) {
	p.renderProject(w, r, "", 0)
}

// renderProject shows a project's report history, optionally with the latest-report error dialog open.
func (p *Portal) renderProject(w http.ResponseWriter, r *http.Request, latestError string, status int) {
	ctx := r.Context()
	project, err := p.store.Project(ctx, r.PathValue("slug"))
	if err != nil || project.Deleting {
		p.deny(w, r, http.StatusNotFound, "project not found")
		return
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	branch := r.URL.Query().Get("branch")
	runs, err := p.store.Runs(ctx, project.Slug, branch, before)
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, msgListReports)
		return
	}
	branches, err := p.store.Branches(ctx, project.Slug)
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot list branches")
		return
	}
	if branch != "" && !slices.Contains(branches, branch) {
		branches = append(branches, branch)
	}
	next := int64(0)
	links, err := p.store.ProjectLinks(ctx)
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot list projects")
		return
	}
	if next, err = p.nextPage(ctx, project.Slug, branch, runs); err != nil {
		p.deny(w, r, http.StatusInternalServerError, msgListReports)
		return
	}
	var canDeleteBranch bool
	if branch != "" && session(r).User.CanManage(project) {
		canDeleteBranch, err = p.store.HasDeletableRuns(ctx, project.Slug, branch)
		if err != nil {
			p.deny(w, r, http.StatusInternalServerError, msgListReports)
			return
		}
	}
	_, latestErr := p.store.Latest(ctx, project.Slug, cmp.Or(branch, project.DefaultBranch))
	p.render(w, r, "project", page{
		CanDeleteBranch: canDeleteBranch,
		HasLatest:       latestErr == nil,
		Title:           project.Name,
		Project:         project,
		Runs:            runs,
		Branch:          branch,
		Branches:        branches,
		Before:          next,
		CurrentBefore:   before,
		LatestError:     latestError,
		ProjectLinks:    links,
		Status:          status,
	})
}

// nextPage returns the "before" cursor of the page after runs, or 0 when runs is the last page.
func (p *Portal) nextPage(ctx context.Context, slug, branch string, runs []model.Run) (int64, error) {
	if len(runs) < store.RunsPageSize {
		return 0, nil
	}
	cursor := runs[len(runs)-1].Sequence
	more, err := p.store.HasOlderRuns(ctx, slug, branch, cursor)
	if err != nil || !more {
		return 0, err
	}
	return cursor, nil
}

// latestPage redirects to the newest published report of a branch (the main branch by default).
func (p *Portal) latestPage(w http.ResponseWriter, r *http.Request) {
	reportURL, err := p.latestURL(r.Context(), r.PathValue("slug"), r.URL.Query().Get("branch"))
	if err != nil {
		status, msg := errorStatus(err)
		p.renderProject(w, r, msg, status)
		return
	}
	http.Redirect(w, r, reportURL, http.StatusFound)
}

func (p *Portal) latestURL(ctx context.Context, slug, branch string) (string, error) {
	project, err := p.store.Project(ctx, slug)
	if err != nil || project.Deleting {
		return "", fail(http.StatusNotFound, "project not found")
	}
	run, err := p.store.Latest(ctx, project.Slug, cmp.Or(branch, project.DefaultBranch))
	if errors.Is(err, store.ErrNotFound) {
		return "", fail(http.StatusNotFound, "no published report for this branch")
	}
	if err != nil {
		return "", fail(http.StatusInternalServerError, "cannot load the latest report")
	}
	return p.config.ReportBaseURL + "/-/view/" + run.ID, nil
}

// signedIn sends anonymous visitors of management pages to the sign-in page.
func signedIn(w http.ResponseWriter, r *http.Request) (model.User, bool) {
	user := session(r).User
	if user.ID == "" {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
	}
	return user, user.ID != ""
}

func (p *Portal) adminPage(w http.ResponseWriter, r *http.Request) {
	user, ok := signedIn(w, r)
	if !ok {
		return
	}
	data, err := p.adminData(r.Context(), user)
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot load administration")
		return
	}
	p.render(w, r, "admin", data)
}

// adminData lists the projects the user manages and, for administrators, every user.
func (p *Portal) adminData(ctx context.Context, user model.User) (page, error) {
	projects, err := p.store.Projects(ctx)
	if err != nil {
		return page{}, err
	}
	data := page{Title: "Administration", Projects: []projectCard{}}
	for _, project := range projects {
		if user.CanManage(project) {
			data.Projects = append(data.Projects, projectCard{Project: project})
		}
	}
	if user.IsAdmin() {
		if data.Users, err = p.store.Users(ctx); err != nil {
			return page{}, err
		}
		// A missing setting means no shared token.
		shared, _ := p.store.Setting(ctx, store.SharedTokenKey)
		data.SharedToken = shared != ""
	}
	return data, nil
}

func (p *Portal) newProjectPage(w http.ResponseWriter, r *http.Request) {
	user, ok := signedIn(w, r)
	if !ok {
		return
	}
	project := model.NewProject()
	project.OwnerID = user.ID
	data, err := p.editData(r.Context(), user, project, true)
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot load project settings")
		return
	}
	p.render(w, r, "edit", data)
}

func (p *Portal) editProjectPage(w http.ResponseWriter, r *http.Request) {
	user, ok := signedIn(w, r)
	if !ok {
		return
	}
	project, err := p.managedProject(r.Context(), user, r.PathValue("slug"))
	if err != nil {
		status, msg := errorStatus(err)
		p.deny(w, r, status, msg)
		return
	}
	data, err := p.editData(r.Context(), user, project, false)
	if err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot load project settings")
		return
	}
	p.render(w, r, "edit", data)
}

// editData is the project settings page: an existing project's tokens and, for administrators,
// the users who can own it.
func (p *Portal) editData(ctx context.Context, user model.User, project model.Project, create bool) (page, error) {
	data := page{Title: "Create project", Project: project, CreateProject: create}
	if !create {
		data.Title = "Manage " + project.Name
		tokens, err := p.store.Tokens(ctx, project.Slug)
		if err != nil {
			return page{}, err
		}
		data.Tokens = tokens
	}
	if user.IsAdmin() {
		users, err := p.store.Users(ctx)
		if err != nil {
			return page{}, err
		}
		data.Users = users
	}
	return data, nil
}
