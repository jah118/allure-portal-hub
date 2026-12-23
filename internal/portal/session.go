package portal

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/httplog"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

func (p *Portal) loginPage(w http.ResponseWriter, r *http.Request) {
	if session(r).User.ID != "" {
		http.Redirect(w, r, loginReturnPath(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	p.render(w, r, "login", page{Title: "Sign in"})
}

// loginFailed shows the sign-in form again with the error; sign-in is a browser form, not JSON.
func (p *Portal) loginFailed(w http.ResponseWriter, r *http.Request, status int, msg string) {
	p.render(w, r, "login", page{Title: "Sign in", Error: msg, Status: status})
}

func (p *Portal) login(w http.ResponseWriter, r *http.Request) {
	if r.ParseForm() != nil {
		p.loginFailed(w, r, http.StatusBadRequest, "invalid form")
		return
	}
	username := r.PostFormValue("username")
	if !p.allowLogin(username, time.Now()) {
		slog.Warn("sign-in rate limited", "username", username, "remote", r.RemoteAddr)
		w.Header().Set("Retry-After", "60")
		p.loginFailed(w, r, http.StatusTooManyRequests, "Too many sign-in attempts. Retry in one minute.")
		return
	}
	defer p.finishLogin()
	u, err := p.store.UserByName(r.Context(), username)
	hash := p.dummyPassword
	if err == nil {
		hash = u.PasswordHash
	}
	ok := auth.CheckPassword(hash, r.PostFormValue("password"))
	if err != nil || !ok || !u.Enabled {
		slog.Warn("sign-in failed", "username", username, "remote", r.RemoteAddr)
		p.loginFailed(w, r, http.StatusOK, "Incorrect username or password")
		return
	}
	token, csrf := model.ID(), model.ID()
	expiresAt := time.Now().Add(p.config.SessionTTL)
	previousHash := ""
	if c, err := r.Cookie(p.sessionCookieName()); err == nil && len(c.Value) <= maxSessionCookie {
		previousHash = auth.Hash(c.Value)
	}
	if err = p.store.AddAuthenticatedSession(r.Context(), auth.Hash(token), u, csrf, previousHash, expiresAt); errors.Is(err, store.ErrNotFound) {
		p.loginFailed(w, r, http.StatusOK, "Incorrect username or password")
		return
	} else if err != nil {
		p.loginFailed(w, r, http.StatusInternalServerError, "Cannot sign in right now. Try again.")
		return
	}
	httplog.Add(r, "user", u.Username, "event", "sign-in")
	http.SetCookie(w, p.sessionCookie(token, int(p.config.SessionTTL.Seconds())))
	http.Redirect(w, r, loginReturnPath(r.PostFormValue("next")), http.StatusSeeOther)
}

func (p *Portal) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(p.sessionCookieName()); err == nil {
		if err = p.store.DeleteSession(r.Context(), auth.Hash(c.Value)); err != nil {
			httpjson.Error(w, http.StatusInternalServerError, "cannot end session")
			return
		}
	}
	http.SetCookie(w, p.sessionCookie("", -1))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (p *Portal) sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     p.sessionCookieName(),
		Value:    value,
		Path:     "/",
		Secure:   p.config.SecureCookies,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	}
}

func (p *Portal) sessionCookieName() string {
	if p.config.SecureCookies {
		// The host prefix prevents sibling report origins from injecting portal cookies.
		return "__Host-" + sessionCookie
	}
	return sessionCookie
}

// getSession tells API clients who is signed in and which CSRF token to send.
func (p *Portal) getSession(w http.ResponseWriter, r *http.Request) {
	s := session(r)
	if s.User.ID == "" {
		httpjson.Error(w, http.StatusUnauthorized, msgSignIn)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"user": s.User, "csrf": s.CSRF})
}

// Only allow local management destinations after authentication.
func loginReturnPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || strings.ContainsAny(raw, "\\\r\n") {
		return adminPath
	}
	if !inAdmin(u.EscapedPath()) {
		return adminPath
	}
	// URL resolution preserves repeated slashes that path.Clean would collapse.
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == ".." {
			return adminPath
		}
	}
	return u.RequestURI()
}

func inAdmin(p string) bool { return p == adminPath || strings.HasPrefix(p, adminPath+"/") }
