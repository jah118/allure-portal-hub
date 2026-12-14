package portal

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/httplog"
	"allure-portal-hub/internal/model"
)

const (
	sessionCookie    = "allure-portal-hub_session"
	adminPath        = "/admin"
	adminProjects    = adminPath + "/projects/"
	maxSessionCookie = 128
	pageCSP          = "default-src 'self'; style-src 'self'; img-src 'self' data:; object-src 'none'; " +
		"frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
)

var crossOrigin = http.NewCrossOriginProtection()

type sessionKey struct{}

// session returns the signed-in session, or a zero session for anonymous requests.
func session(r *http.Request) model.Session {
	v, _ := r.Context().Value(sessionKey{}).(model.Session)
	return v
}

// middleware sets security headers, loads the session and protects every state change:
// same-origin requests only, a body limit, and a signed-in user with a valid CSRF token.
// Sign-in itself only needs to be same-origin.
func (p *Portal) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", pageCSP)
		w.Header().Set("Cache-Control", "no-store")
		if c, err := r.Cookie(p.sessionCookieName()); err == nil && len(c.Value) <= maxSessionCookie {
			if s, err := p.store.Session(r.Context(), auth.Hash(c.Value)); err == nil {
				r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, s))
				httplog.Add(r, "user", s.User.Username)
			}
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		// Rejects browser requests from other origins, including the sibling report origin.
		if crossOrigin.Check(r) != nil {
			p.deny(w, r, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, httpjson.MaxBody)
		// Open project creation has no session to protect; it is still same-origin and size-limited.
		if r.URL.Path == "/login" || (r.URL.Path == "/projects" && p.config.AnonymousProjects) {
			next.ServeHTTP(w, r)
			return
		}
		s := session(r)
		if s.User.ID == "" {
			p.deny(w, r, http.StatusUnauthorized, msgSignIn)
			return
		}
		csrf := r.Header.Get("X-CSRF-Token")
		if !isJSON(r) {
			if r.ParseForm() != nil {
				p.deny(w, r, http.StatusBadRequest, "invalid form")
				return
			}
			csrf = r.FormValue("csrf")
		}
		if csrf == "" || subtle.ConstantTimeCompare([]byte(csrf), []byte(s.CSRF)) != 1 {
			p.deny(w, r, http.StatusForbidden, "invalid CSRF token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Content-Type"), "application/json")
}

func isAPI(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/")
}

// deny answers API requests with a JSON error and browser requests with an error page.
func (p *Portal) deny(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if isAPI(r) {
		httpjson.Error(w, status, msg)
		return
	}
	title := http.StatusText(status)
	if r.Method == http.MethodPost {
		title = "Could not save changes"
	}
	p.render(w, r, "error", page{Title: title, Error: msg, Status: status})
}
