package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"allure-portal-hub/internal/model"
)

func TestTokenNameLimits(t *testing.T) {
	h, _, u := testHub(t)
	sessionClient(t, h, u) // signs u in with CSRF token "csrf"
	post := func(name string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"name": name})
		r := httptest.NewRequest("POST", "/api/v1/admin/projects/one/tokens", strings.NewReader(string(body)))
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "session-" + u.ID})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", "csrf")
		w := httptest.NewRecorder()
		h.Portal().ServeHTTP(w, r)
		return w
	}
	for _, name := range []string{"", "   ", strings.Repeat("n", 101)} {
		rejected(t, fmt.Sprintf("%d-byte token name", len(name)), post(name), http.StatusBadRequest, "token name must contain 1–100 bytes")
	}
	if tokens, _ := h.Store.Tokens(context.Background(), "one"); len(tokens) != 0 {
		t.Fatalf("rejected names created tokens: %+v", tokens)
	}
	if w := post(strings.Repeat("n", 100)); w.Code != http.StatusCreated {
		t.Fatalf("100-byte token name: %d %s", w.Code, w.Body)
	}
}

// The registry must always keep one enabled administrator, whether the last one is demoted or disabled.
func TestLastAdministratorStays(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	u.Role = model.RoleAdmin
	if err := h.Store.SaveUser(ctx, u, false); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(model.User) model.User{
		"demote":  func(v model.User) model.User { v.Role = model.RoleDeveloper; return v },
		"disable": func(v model.User) model.User { v.Enabled = false; return v },
	} {
		if err := h.Store.SaveUser(ctx, change(u), false); err == nil {
			t.Fatalf("%s removed the last administrator", name)
		}
		if saved, _ := h.Store.User(ctx, u.ID); saved.Role != model.RoleAdmin || !saved.Enabled {
			t.Fatalf("%s changed the last administrator: %+v", name, saved)
		}
	}
	// With a second administrator, either change is allowed.
	addAdmin(t, h)
	u.Role = model.RoleDeveloper
	if err := h.Store.SaveUser(ctx, u, false); err != nil {
		t.Fatalf("demote with another administrator: %v", err)
	}
}
