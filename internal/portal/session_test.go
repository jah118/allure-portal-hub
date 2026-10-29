package portal

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

func TestLoginLimits(t *testing.T) {
	t.Run("account rolling window", func(t *testing.T) {
		p := &Portal{}
		now := time.Unix(100, 0)
		for i := 0; i < accountLoginsPerMinute; i++ {
			if !p.allowLogin("owner", now) {
				t.Fatal("initial account attempt rejected")
			}
			p.finishLogin()
		}
		if p.allowLogin("owner", now.Add(59*time.Second)) {
			t.Fatal("rolling account limit bypassed")
		}
		if !p.allowLogin("other", now.Add(59*time.Second)) {
			t.Fatal("account limit affected another user")
		}
		p.finishLogin()
		if !p.allowLogin("owner", now.Add(time.Minute)) {
			t.Fatal("expired attempts still block account")
		}
		p.finishLogin()
	})
	t.Run("global budget", func(t *testing.T) {
		p := &Portal{}
		now := time.Now()
		for i := 0; i < loginsPerMinute; i++ {
			if !p.allowLogin(fmt.Sprint(i), now) {
				t.Fatalf("global limit rejected attempt %d", i)
			}
			p.finishLogin()
		}
		if p.allowLogin("new account", now.Add(59*time.Second)) {
			t.Fatal("changing usernames bypassed the global limit")
		}
		if !p.allowLogin("new account", now.Add(time.Minute)) {
			t.Fatal("global budget did not recover")
		}
		p.finishLogin()
	})
	t.Run("concurrent hashing", func(t *testing.T) {
		p := &Portal{}
		var admitted atomic.Int32
		var group sync.WaitGroup
		for i := 0; i < 100; i++ {
			group.Add(1)
			go func() {
				defer group.Done()
				if p.allowLogin(fmt.Sprint(i), time.Now()) {
					admitted.Add(1)
				}
			}()
		}
		group.Wait()
		if got := admitted.Load(); got != concurrentLogins {
			t.Fatalf("admitted %d concurrent hashes, want %d", got, concurrentLogins)
		}
		p.finishLogin()
		if !p.allowLogin("after completion", time.Now()) {
			t.Fatal("completed hashing did not release a slot")
		}
	})
}

func TestSessionCookieScope(t *testing.T) {
	for _, secure := range []bool{false, true} {
		p := &Portal{config: &config.Config{SecureCookies: secure}}
		cookie := p.sessionCookie("secret", 60)
		want := sessionCookie
		if secure {
			want = "__Host-" + sessionCookie
		}
		if cookie.Name != want || cookie.Secure != secure || cookie.Domain != "" || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
			t.Fatalf("unsafe session cookie scope: %+v", cookie)
		}
		if expired := p.sessionCookie("", -1); expired.Name != want || expired.MaxAge != -1 {
			t.Fatal("logout does not expire the active cookie name")
		}
	}
}

func TestLoginRotatesPresentedSession(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Close() })
	password := "a long account password"
	hash, err := auth.Password(password)
	if err != nil {
		t.Fatal(err)
	}
	u := model.User{ID: model.ID(), Username: "owner", PasswordHash: hash, Role: model.RoleDeveloper, Enabled: true}
	if err = s.SaveUser(ctx, u, true); err != nil {
		t.Fatal(err)
	}
	c := config.Defaults()
	c.SecureCookies = true
	c.SessionTTL = 90 * time.Second
	p := &Portal{config: &c, store: s, dummyPassword: hash}
	if err = s.AddSession(ctx, auth.Hash("previous"), u.ID, "old-csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{"username": {u.Username}, "password": {password}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: p.sessionCookieName(), Value: "previous"})
	w := httptest.NewRecorder()
	p.login(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin" {
		t.Fatalf("login failed: %d %s", w.Code, w.Body)
	}
	if _, err = s.Session(ctx, auth.Hash("previous")); err != store.ErrNotFound {
		t.Fatalf("presented session survived login: %v", err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != p.sessionCookieName() || cookies[0].Value == "previous" {
		t.Fatal("login did not rotate session cookie")
	}
	if _, err = s.Session(ctx, auth.Hash(cookies[0].Value)); err != nil {
		t.Fatalf("new session unavailable: %v", err)
	}
	if cookies[0].MaxAge != 90 {
		t.Fatalf("configured cookie lifetime: %d", cookies[0].MaxAge)
	}
	var expires int64
	if err := s.DB.QueryRowContext(ctx, "SELECT expires_at FROM sessions WHERE hash=?", auth.Hash(cookies[0].Value)).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	remaining := time.Until(time.Unix(expires, 0))
	if remaining < 85*time.Second || remaining > 90*time.Second {
		t.Fatalf("configured database lifetime: %s", remaining)
	}
	if p.loginLimiter.active != 0 {
		t.Fatal("login leaked a hashing slot")
	}
}

func TestCrossOriginStateChangesRejected(t *testing.T) {
	p := &Portal{config: &config.Config{BaseURL: "http://portal.example"}}
	handler := p.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for name, header := range map[string][2]string{
		"report origin":    {"Origin", "http://reports.example"},
		"same-site report": {"Sec-Fetch-Site", "same-site"},
		"cross-site":       {"Sec-Fetch-Site", "cross-site"},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://portal.example/login", nil)
		r.Header.Set(header[0], header[1])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "http://portal.example/login", nil)
	r.Header.Set("Origin", "http://portal.example")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	if handler.ServeHTTP(w, r); w.Code != http.StatusNoContent {
		t.Fatalf("same-origin login rejected: %d", w.Code)
	}
}

func TestLoginRateLimitShowsSignInPage(t *testing.T) {
	p := &Portal{config: &config.Config{}}
	for i := 0; i < accountLoginsPerMinute; i++ {
		p.allowLogin("owner", time.Now())
		p.finishLogin()
	}
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("username=owner&password=x"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	p.login(w, r)
	if w.Code != http.StatusTooManyRequests || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(w.Body.String(), "Too many sign-in attempts") || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("rate-limited login: %d %s %s", w.Code, w.Header(), w.Body)
	}
}
