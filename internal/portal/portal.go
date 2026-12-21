// Package portal serves the portal origin: the HTML pages, their form posts under /admin, the JSON
// management API under /api/v1 and its documentation.
package portal

import (
	"context"
	"net/http"
	"sync"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/publication"
	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

type Portal struct {
	// config is shared with the caller so configuration changes apply to later requests.
	config      *config.Config
	store       *store.Store
	storage     *storage.Client
	publication *publication.Service

	// dummyPassword keeps sign-in timing the same for unknown usernames.
	dummyPassword string

	loginMu      sync.Mutex
	loginLimiter loginLimiter
}

func New(c *config.Config, svc *publication.Service) (*Portal, error) {
	dummy, err := auth.Password(model.ID())
	if err != nil {
		return nil, err
	}
	return &Portal{
		config:        c,
		store:         svc.Store,
		storage:       svc.Storage,
		publication:   svc,
		dummyPassword: dummy,
	}, nil
}

// Handler routes the portal origin.
func (p *Portal) Handler() http.Handler {
	mux := http.NewServeMux()

	// Assets, documentation and health.
	mux.HandleFunc("GET /style.css", static("static/style.css", "text/css; charset=utf-8", true))
	mux.HandleFunc("GET /page.js", static("static/page.js", "text/javascript; charset=utf-8", false))
	mux.HandleFunc("GET /logo.svg", static("static/logo.svg", "image/svg+xml", true))
	mux.HandleFunc("GET /docs", p.docsPage)
	mux.HandleFunc("GET /docs/init.js", static("static/docs.js", "text/javascript; charset=utf-8", false))
	mux.HandleFunc("GET /openapi.json", p.openAPI)
	mux.HandleFunc("GET /healthz", p.Health)

	// Pages.
	mux.HandleFunc("GET /{$}", p.homePage)
	mux.HandleFunc("GET /login", p.loginPage)
	mux.HandleFunc("POST /login", p.login)
	mux.HandleFunc("POST /logout", p.logout)
	mux.HandleFunc("GET /p/{slug}", p.projectPage)
	mux.HandleFunc("GET /p/{slug}/latest", p.latestPage)
	mux.HandleFunc("GET /projects/new", p.openProjectPage)
	mux.HandleFunc("POST /projects", p.createOpenProjectForm)
	mux.HandleFunc("GET /admin", p.adminPage)
	mux.HandleFunc("GET /admin/projects/new", p.newProjectPage)
	mux.HandleFunc("GET /admin/projects/{slug}", p.editProjectPage)

	// HTML form posts. Each redirects on success or re-renders its page with the error.
	mux.HandleFunc("POST /admin/projects", p.manage(p.createProjectForm))
	mux.HandleFunc("POST /admin/projects/{slug}", p.manage(p.updateProjectForm))
	mux.HandleFunc("POST /admin/projects/{slug}/adopt", p.manage(p.adoptProjectForm))
	mux.HandleFunc("POST /admin/projects/{slug}/delete", p.manage(p.deleteProjectForm))
	mux.HandleFunc("POST /admin/projects/{slug}/tokens", p.manage(p.createTokenForm))
	mux.HandleFunc("POST /admin/projects/{slug}/tokens/{id}/rotate", p.manage(p.rotateTokenForm))
	mux.HandleFunc("POST /admin/projects/{slug}/tokens/{id}/revoke", p.manage(p.revokeTokenForm))
	mux.HandleFunc("POST /admin/projects/{slug}/reports/{id}/delete", p.manage(p.deleteReportForm))
	mux.HandleFunc("POST /admin/projects/{slug}/branches/delete", p.manage(p.deleteBranchForm))
	mux.HandleFunc("POST /admin/shared-token", p.manage(p.sharedTokenForm))
	mux.HandleFunc("POST /admin/shared-token/revoke", p.manage(p.revokeSharedTokenForm))
	mux.HandleFunc("POST /admin/users", p.manage(p.createUserForm))
	mux.HandleFunc("POST /admin/users/{id}", p.manage(p.updateUserForm))

	// JSON API, routed from internal/api/openapi.yaml.
	p.registerAPI(mux)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpjson.Error(w, http.StatusNotFound, "not found")
	})

	return p.middleware(mux)
}

// manage wraps a management handler: it requires a signed-in user and holds the publishing lock so
// changes never race CI uploads.
func (p *Portal) manage(handle func(w http.ResponseWriter, r *http.Request, user model.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := session(r).User
		if user.ID == "" {
			p.deny(w, r, http.StatusUnauthorized, msgSignIn)
			return
		}
		defer p.publication.Exclusive()()
		// Revalidate after waiting: revocation or a role change may have happened under this lock.
		cookie, err := r.Cookie(p.sessionCookieName())
		if err != nil || len(cookie.Value) > maxSessionCookie {
			p.deny(w, r, http.StatusUnauthorized, msgSignIn)
			return
		}
		current, err := p.store.Session(r.Context(), auth.Hash(cookie.Value))
		previous := session(r)
		if err != nil || current.User.ID != previous.User.ID || current.CSRF != previous.CSRF {
			p.deny(w, r, http.StatusUnauthorized, msgSignIn)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, current))
		handle(w, r, current.User)
	}
}
