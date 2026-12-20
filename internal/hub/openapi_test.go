package hub

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"allure-portal-hub/internal/model"
)

func TestOpenAPIContract(t *testing.T) {
	h, _, _ := testHub(t)
	// Swapping the defaults must not replace one origin twice or mutate later responses.
	for _, origins := range [][2]string{{"http://localhost:8081", "http://localhost:8080"}, {"https://hub.example.com", "https://reports.example.com"}} {
		h.Config.BaseURL, h.Config.ReportBaseURL = origins[0], origins[1]
		w := request(h.Portal(), "GET", "/openapi.json", "", nil)
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("spec: %d %s", w.Code, w.Body.String())
		}
		var doc map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if doc["openapi"] != "3.1.0" || doc["servers"].([]any)[0].(map[string]any)["url"] != origins[0] {
			t.Fatal("incorrect OpenAPI version or portal origin")
		}
		paths := doc["paths"].(map[string]any)
		seen := map[string]bool{}
		for path, raw := range paths {
			item := raw.(map[string]any)
			_, native := item["servers"]
			if native && item["servers"].([]any)[0].(map[string]any)["url"] != origins[1] {
				t.Errorf("incorrect report origin: %s", path)
			}
			for method, rawOp := range item {
				if method == "servers" {
					continue
				}
				op := rawOp.(map[string]any)
				id := op["operationId"].(string)
				if id == "" || seen[id] {
					t.Errorf("missing or duplicate operationId: %s", id)
				}
				seen[id] = true
				if native && strings.HasPrefix(path, "/api/") && path != "/api/ping" {
					if !reflect.DeepEqual(op["security"], []any{map[string]any{"ProjectToken": []any{}}}) {
						t.Errorf("missing project bearer authentication: %s", path)
					}
				} else if !native && method != "get" && path != "/login" {
					if !reflect.DeepEqual(op["security"], []any{map[string]any{"Session": []any{}, "CSRF": []any{}}}) {
						t.Errorf("session and CSRF must both be required: %s", path)
					}
				}
			}
		}
		for _, private := range []string{"/api/token", "/api/projects/main-branch"} {
			if _, exists := paths[private]; exists {
				t.Errorf("private Storage route documented: %s", private)
			}
		}
		checkOpenAPIModels(t, doc["components"].(map[string]any)["schemas"].(map[string]any))
	}
}

// TestOpenAPIRoutesExist sends every documented operation to its origin's router: none may fall
// through to the router's "not found" or "method not allowed" answer.
func TestOpenAPIRoutesExist(t *testing.T) {
	h, _, _ := testHub(t)
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(request(h.Portal(), "GET", "/openapi.json", "", nil).Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	placeholders := strings.NewReplacer("{slug}", "one", "{id}", "some-id", "{path}", "index.html", "{branch}", "feature/x")
	for path, item := range doc.Paths {
		handler := h.Portal()
		if _, native := item["servers"]; native {
			handler = h.Reports()
		}
		for method := range item {
			if method == "servers" || method == "parameters" {
				continue
			}
			w := request(handler, strings.ToUpper(method), placeholders.Replace(path), "", nil)
			body := strings.TrimSpace(w.Body.String())
			if w.Code == http.StatusMethodNotAllowed || body == `{"error":"not found"}` || strings.HasPrefix(body, "404 page not found") {
				t.Errorf("documented %s %s is not routed: %d %s", strings.ToUpper(method), path, w.Code, body)
			}
		}
	}
}

func checkOpenAPIModels(t *testing.T, schemas map[string]any) {
	t.Helper()
	for name, modelType := range map[string]reflect.Type{
		"User": reflect.TypeFor[model.User](), "Project": reflect.TypeFor[model.Project](),
		"Run": reflect.TypeFor[model.Run](), "Token": reflect.TypeFor[model.Token](),
		"Summary": reflect.TypeFor[model.Summary](), "Metadata": reflect.TypeFor[model.Metadata](),
	} {
		schema := schemas[name].(map[string]any)
		properties := schema["properties"].(map[string]any)
		required := map[string]bool{}
		fields, _ := schema["required"].([]any) // omitted when empty
		for _, field := range fields {
			required[field.(string)] = true
		}
		count := 0
		for i := 0; i < modelType.NumField(); i++ {
			tag := strings.Split(modelType.Field(i).Tag.Get("json"), ",")
			if tag[0] == "-" {
				continue
			}
			count++
			if properties[tag[0]] == nil || required[tag[0]] != (len(tag) == 1) {
				t.Errorf("schema drift: %s.%s", name, tag[0])
			}
		}
		if count != len(properties) {
			t.Errorf("schema %s has fields absent from the response model", name)
		}
	}
}

func TestAPIDocsStayOnPortal(t *testing.T) {
	h, _, _ := testHub(t)
	for path, contentType := range map[string]string{"/docs": "text/html", "/docs/init.js": "text/javascript", "/openapi.json": "application/json"} {
		w := request(h.Portal(), http.MethodGet, path, "", nil)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), contentType) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if path == "/docs" && (!strings.Contains(w.Body.String(), "integrity=\"sha384-") || !strings.Contains(w.Body.String(), "/openapi.json")) {
			t.Fatal("docs must pin the viewer and provide a direct spec link")
		}
		if path == "/docs" && (strings.Contains(w.Body.String(), "/style.css") || strings.Contains(w.Body.String(), `id="api-reference"`)) {
			t.Fatal("avoid portal CSS collisions and Scalar's reserved auto-mount target")
		}
		if w = request(h.Reports(), http.MethodGet, path, "", nil); w.Code != 404 {
			t.Fatalf("docs exposed on report origin: %s: %d", path, w.Code)
		}
	}
	docs := request(h.Portal(), "GET", "/docs", "", nil).Header().Get("Content-Security-Policy")
	login := request(h.Portal(), "GET", "/login", "", nil).Header().Get("Content-Security-Policy")
	if !strings.Contains(docs, "script-src 'self' https://cdn.jsdelivr.net/") || strings.Contains(login, "cdn.jsdelivr.net") || strings.Contains(login, "'unsafe-inline'") {
		t.Fatal("documentation script/style policy must not weaken management pages")
	}
}

func TestPortalSessionNavigation(t *testing.T) {
	h, _, u := testHub(t)
	if w := request(h.Portal(), "GET", "/docs", "", nil); !strings.Contains(w.Body.String(), `href="/login"`) {
		t.Error("anonymous API navigation should offer sign in")
	}
	do := sessionClient(t, h, u)
	w := do("GET", "/docs", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="/admin"`) || strings.Contains(w.Body.String(), `href="/login"`) {
		t.Error("signed-in API navigation should offer Manage instead of Sign in")
	}
	for path, want := range map[string]string{
		"/login":                          "/admin",
		"/login?next=/admin/projects/one": "/admin/projects/one",
		"/login?next=https://example.com": "/admin",
	} {
		w := do("GET", path, "")
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != want {
			t.Errorf("%s: got %d %q, want redirect to %s", path, w.Code, w.Header().Get("Location"), want)
		}
	}
}
