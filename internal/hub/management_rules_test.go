package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTokenNameLimits(t *testing.T) {
	h, _, u := testHub(t)
	do := sessionClient(t, h, u)
	post := func(name string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"name": name})
		return do("POST", "/api/v1/admin/projects/one/tokens", "csrf", string(body))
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
