package portal

import (
	"encoding/json"
	"net/http"
	"strings"

	"allure-portal-hub/internal/api"
)

// docsCSP allows the pinned API reference viewer on the docs page only; other pages keep the strict policy.
const docsCSP = "default-src 'self'; " +
	"script-src 'self' https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.76.0/dist/browser/standalone.js; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; " +
	"object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

var (
	openAPISpec = mustSpec()
	docsHTML    = mustRead("web/docs.html")
)

// mustSpec returns the contract embedded by oapi-codegen as JSON.
func mustSpec() []byte {
	spec, err := api.GetSwagger()
	if err != nil {
		panic(err)
	}
	b, err := json.Marshal(spec)
	if err != nil {
		panic(err)
	}
	return b
}

// openAPI serves the spec with this deployment's portal and report origins as its servers.
func (p *Portal) openAPI(w http.ResponseWriter, r *http.Request) {
	portal, _ := json.Marshal(p.config.BaseURL)
	reports, _ := json.Marshal(p.config.ReportBaseURL)
	spec := strings.NewReplacer(
		`"http://localhost:8080"`, string(portal),
		`"http://localhost:8081"`, string(reports),
	).Replace(string(openAPISpec))
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(spec))
}

func docsPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", docsCSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(docsHTML)
}
