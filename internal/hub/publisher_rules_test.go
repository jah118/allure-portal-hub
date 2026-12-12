package hub

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/publication"
)

// These tests pin the rules CI publishers meet at the gateway, so a changed limit or check fails here.

func setOutage(f *fakeStorage, down bool) {
	f.mu.Lock()
	f.outage = down
	f.mu.Unlock()
}

func TestCreateReportValidation(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	post := func(id, branch, name string) *httptest.ResponseRecorder {
		body := `{"reportUuid":` + strconv.Quote(id) + `,"branch":` + strconv.Quote(branch) + `,"reportName":` + strconv.Quote(name) + `}`
		return request(h.Reports(), "POST", "/api/reports", token, []byte(body))
	}
	for _, tc := range []struct{ name, id, branch, report string }{
		{"reserved ID", "assets", "main", ""},
		{"path ID", "../x", "main", ""},
		{"empty branch", "id-1", "", ""},
		{"padded branch", "id-2", " main", ""},
		{"newline branch", "id-3", "a\nb", ""},
		{"long branch", "id-4", strings.Repeat("b", 256), ""},
		{"name over limit", "id-5", "main", strings.Repeat("n", 501)},
	} {
		rejected(t, tc.name, post(tc.id, tc.branch, tc.report), http.StatusBadRequest, "invalid report ID, branch, or name")
	}
	if w := post("edge", strings.Repeat("b", 255), strings.Repeat("n", 500)); w.Code != http.StatusOK {
		t.Fatalf("limits are inclusive: %d %s", w.Code, w.Body)
	}
	if run := mustRun(t, h, "edge"); run.ProjectSlug != "one" || run.Name != strings.Repeat("n", 500) || run.State != model.StateDraft {
		t.Fatalf("stored draft: %+v", run)
	}
}

func TestCompletedReportsAreImmutable(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "done")
	complete := func() *httptest.ResponseRecorder {
		return request(h.Reports(), "POST", "/api/reports/done/complete", token, []byte(`{"historyPoint":{}}`))
	}
	if w := complete(); w.Code != http.StatusOK {
		t.Fatalf("complete: %d %s", w.Code, w.Body)
	}
	if state := mustRun(t, h, "done").State; state != model.StateReady {
		t.Fatalf("state after completion: %s", state)
	}
	for _, req := range []struct{ name, method, path, body string }{
		{"recreate", "POST", "/api/reports", `{"reportUuid":"done","branch":"feature/one"}`},
		{"rename", "PUT", "/api/reports/done", `{"branch":"feature/one","name":"new"}`},
		{"upload", "PUT", "/api/reports/done/files?path=index.html", "replaced"},
	} {
		rejected(t, req.name, request(h.Reports(), req.method, req.path, token, []byte(req.body)), http.StatusConflict, "immutable")
	}
	rejected(t, "CI delete", request(h.Reports(), "POST", "/api/report/done/delete", token, []byte(`{}`)),
		http.StatusForbidden, "only project owners can delete completed reports")
	if w := complete(); w.Code != http.StatusOK {
		t.Fatalf("repeated completion must stay idempotent: %d %s", w.Code, w.Body)
	}
	if run := mustRun(t, h, "done"); run.State != model.StateReady || run.Name != "Build 42" {
		t.Fatalf("a refused change altered the report: %+v", run)
	}
}

func TestDraftUpdateRules(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "draft")
	put := func(body string) *httptest.ResponseRecorder {
		return request(h.Reports(), "PUT", "/api/reports/draft", token, []byte(body))
	}
	rejected(t, "branch change", put(`{"branch":"main","name":"x"}`), http.StatusConflict, "report branch cannot change")
	rejected(t, "long name", put(`{"branch":"feature/one","name":"`+strings.Repeat("n", 501)+`"}`), http.StatusBadRequest, "exceeds 500 bytes")
	if run := mustRun(t, h, "draft"); run.Name != "Build 42" || run.Branch != "feature/one" {
		t.Fatalf("a rejected update changed the draft: %+v", run)
	}
	longest := strings.Repeat("n", 500)
	if w := put(`{"branch":"feature/one","name":"` + longest + `"}`); w.Code != http.StatusOK {
		t.Fatalf("rename at the limit: %d %s", w.Code, w.Body)
	}
	if run := mustRun(t, h, "draft"); run.Name != longest {
		t.Fatalf("draft after rename: %+v", run)
	}
}

func TestCIMetadataValidation(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "meta")
	send := func(body string) *httptest.ResponseRecorder {
		return request(h.Reports(), "POST", "/api/reports/meta/metadata", token, []byte(body))
	}
	for _, tc := range []struct{ name, body string }{
		{"long commit", `{"commitSha":"` + strings.Repeat("a", 129) + `"}`},
		{"long PR number", `{"prNumber":"` + strings.Repeat("1", 21) + `"}`},
		{"bad target branch", `{"targetBranch":" main"}`},
		{"script build URL", `{"buildUrl":"javascript:alert(1)"}`},
		{"relative PR URL", `{"prUrl":"/pulls/1"}`},
		{"credentials in URL", `{"buildUrl":"https://user:pass@ci.example/1"}`},
		{"host-less build URL", `{"buildUrl":"https:///1"}`},
	} {
		rejected(t, tc.name, send(tc.body), http.StatusBadRequest, "invalid CI metadata")
	}
	if run := mustRun(t, h, "meta"); run.Metadata != (model.Metadata{}) {
		t.Fatalf("rejected metadata was stored: %+v", run.Metadata)
	}
	ok := `{"commitSha":"` + strings.Repeat("a", 128) + `","prNumber":"` + strings.Repeat("1", 20) +
		`","targetBranch":"main","buildUrl":"https://ci.example/1","prUrl":"http://git.example/pr/1"}`
	if w := send(ok); w.Code != http.StatusOK {
		t.Fatalf("limits are inclusive: %d %s", w.Code, w.Body)
	}
	if m := mustRun(t, h, "meta").Metadata; m.CommitSHA != strings.Repeat("a", 128) || m.PRNumber != strings.Repeat("1", 20) ||
		m.BuildURL != "https://ci.example/1" || m.PRURL != "http://git.example/pr/1" || m.TargetBranch != "main" {
		t.Fatalf("stored metadata: %+v", m)
	}
}

func TestStorageFailureMarksDraftFailedAndAllowsRetry(t *testing.T) {
	h, f, _ := testHub(t)
	token := credential(t, h, "one")
	body := []byte(`{"reportUuid":"flaky","branch":"main"}`)
	setOutage(f, true)
	rejected(t, "create during outage", request(h.Reports(), "POST", "/api/reports", token, body), http.StatusBadGateway, "retry safely")
	if run := mustRun(t, h, "flaky"); run.State != model.StateFailed || run.PublicationError != publication.MsgDraftFailed {
		t.Fatalf("failed creation: state %s error %q", run.State, run.PublicationError)
	}
	setOutage(f, false)
	if w := request(h.Reports(), "POST", "/api/reports", token, body); w.Code != http.StatusOK {
		t.Fatalf("retry after outage: %d %s", w.Code, w.Body)
	}
	if state := mustRun(t, h, "flaky").State; state != model.StateDraft {
		t.Fatalf("retried draft: %s", state)
	}
}

func TestCIDeletesItsOwnDraft(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "discard")
	if w := request(h.Reports(), "POST", "/api/report/discard/delete", credential(t, h, "two"), []byte(`{}`)); w.Code != http.StatusNotFound {
		t.Fatalf("other project's token: %d %s", w.Code, w.Body)
	}
	if state := mustRun(t, h, "discard").State; state != model.StateDraft {
		t.Fatalf("a refused delete changed the draft: %s", state)
	}
	if w := request(h.Reports(), "POST", "/api/report/discard/delete", token, []byte(`{}`)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"deleted":true`) {
		t.Fatalf("delete draft: %d %s", w.Code, w.Body)
	}
	if state := mustRun(t, h, "discard").State; state != model.StateFailed {
		t.Fatalf("discarded draft state: %s", state)
	}
}

func TestCompletionNeedsHistoryPoint(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "point")
	rejected(t, "missing history point", request(h.Reports(), "POST", "/api/reports/point/complete", token, []byte(`{}`)),
		http.StatusBadRequest, "historyPoint is required")
	if state := mustRun(t, h, "point").State; state != model.StateDraft {
		t.Fatalf("a rejected completion changed the draft: %s", state)
	}
}

func TestTokenLengthLimit(t *testing.T) {
	h, _, _ := testHub(t)
	rejected(t, "over the limit", request(h.Reports(), "GET", "/api/history", strings.Repeat("t", 4097), nil),
		http.StatusUnauthorized, "project token required")
	// A token at the limit is looked up, so it fails as unknown rather than as malformed.
	rejected(t, "at the limit", request(h.Reports(), "GET", "/api/history", strings.Repeat("t", 4096), nil),
		http.StatusUnauthorized, "invalid or revoked project token")
	rejected(t, "not a bearer token", request(h.Reports(), "GET", "/api/history", "", nil),
		http.StatusUnauthorized, "project token required")
}

func TestHistoryLimitDefaultsToTen(t *testing.T) {
	h, f, _ := testHub(t)
	token := credential(t, h, "one")
	for query, want := range map[string]string{"": "10", "?limit=3": "3"} {
		if w := request(h.Reports(), "GET", "/api/history"+query, token, nil); w.Code != http.StatusOK {
			t.Fatalf("history%s: %d %s", query, w.Code, w.Body)
		}
		f.mu.Lock()
		got := f.historyLimit
		f.mu.Unlock()
		if got != want {
			t.Fatalf("history%s sent limit %q, want %q", query, got, want)
		}
	}
}

// The publisher sends CI metadata after Allure completes the report, so ready reports accept it.
func TestMetadataAfterCompletion(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "ready")
	if w := request(h.Reports(), "POST", "/api/reports/ready/complete", token, []byte(`{"historyPoint":{}}`)); w.Code != http.StatusOK {
		t.Fatalf("complete: %d %s", w.Code, w.Body)
	}
	if w := request(h.Reports(), "POST", "/api/reports/ready/metadata", token, []byte(`{"commitSha":"abc"}`)); w.Code != http.StatusOK {
		t.Fatalf("metadata on a ready report: %d %s", w.Code, w.Body)
	}
	if sha := mustRun(t, h, "ready").Metadata.CommitSHA; sha != "abc" {
		t.Fatalf("stored commit: %q", sha)
	}
	create(t, h, token, "dropped")
	if w := request(h.Reports(), "POST", "/api/report/dropped/delete", token, []byte(`{}`)); w.Code != http.StatusOK {
		t.Fatalf("discard: %d %s", w.Code, w.Body)
	}
	rejected(t, "metadata on a failed report", request(h.Reports(), "POST", "/api/reports/dropped/metadata", token, []byte(`{"commitSha":"abc"}`)),
		http.StatusConflict, "immutable")
}

func TestUploadLimitsAndStorageRejection(t *testing.T) {
	h, f, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "files")
	upload := func(path, body string) *httptest.ResponseRecorder {
		return request(h.Reports(), "PUT", "/api/reports/files/files?path="+path, token, []byte(body))
	}
	h.Config.MaxUploadBytes = 4
	if w := upload("index.html", "four"); w.Code != http.StatusOK {
		t.Fatalf("upload at MAX_UPLOAD_BYTES: %d %s", w.Code, w.Body)
	}
	rejected(t, "upload over MAX_UPLOAD_BYTES", upload("index.html", "five!"), http.StatusRequestEntityTooLarge, "MAX_UPLOAD_BYTES")
	if w := upload("empty.txt", ""); w.Code != http.StatusOK {
		t.Fatalf("empty file: %d %s", w.Code, w.Body)
	}
	h.Config.MaxUploadBytes = 2 << 20

	long := strings.Repeat("p", 2043) + ".html" // 2048 bytes
	if w := upload(long, "x"); w.Code != http.StatusOK {
		t.Fatalf("2048-byte path: %d %s", w.Code, w.Body)
	}
	for name, path := range map[string]string{
		"2049-byte path": "p" + long,
		"traversal":      "../index.html",
		"absolute":       "/index.html",
		"backslash":      `a\b.html`,
		"drive letter":   "c:x.html",
		"dot":            ".",
	} {
		rejected(t, name, upload(url.QueryEscape(path), "x"), http.StatusBadRequest, "one safe relative path is required")
	}

	if mustRun(t, h, "files").PublicationError != "" {
		t.Fatal("accepted uploads recorded an error")
	}
	f.mu.Lock()
	f.uploadStatus = http.StatusBadRequest
	f.mu.Unlock()
	rejected(t, "Storage refuses the file", upload("data.json", "{}"), http.StatusBadRequest, "storage rejected the request")
	if got := mustRun(t, h, "files").PublicationError; got != publication.MsgUploadFailed {
		t.Fatalf("refused upload recorded %q", got)
	}
}

func TestSummaryUploadUpdatesCatalog(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	upload := func(id, summary string) {
		t.Helper()
		create(t, h, token, id)
		if w := request(h.Reports(), "PUT", "/api/reports/"+id+"/files?path=awesome/summary.json", token, []byte(summary)); w.Code != http.StatusOK {
			t.Fatalf("summary upload: %d %s", w.Code, w.Body)
		}
	}

	upload("stats", `{"stats":{"total":2,"passed":1,"failed":1},"ci":{"pipelineRunUrl":"https://ci.example/7","pullRequest":{"id":"9","url":"javascript:alert(1)"}}}`)
	run := mustRun(t, h, "stats")
	if run.Summary.Total != 2 || run.Summary.Failed != 1 || run.Summary.Outcome() != "failures" {
		t.Fatalf("summary stats: %+v", run.Summary)
	}
	// Valid CI links are kept; unsafe ones are dropped rather than shown as links.
	if run.Metadata.BuildURL != "https://ci.example/7" || run.Metadata.PRURL != "" || run.Metadata.PRNumber != "9" {
		t.Fatalf("summary CI links: %+v", run.Metadata)
	}

	// Allure 2 style summaries keep the counts under "statistic".
	upload("legacy", `{"statistic":{"total":3,"passed":3}}`)
	if s := mustRun(t, h, "legacy").Summary; s.Total != 3 || s.Passed != 3 {
		t.Fatalf("legacy statistic: %+v", s)
	}

	for id, summary := range map[string]string{
		"huge":     `{"stats":{"total":100000001,"passed":1}}`,
		"negative": `{"stats":{"total":-1}}`,
		"broken":   `{"stats":`,
	} {
		upload(id, summary)
		if s := mustRun(t, h, id).Summary; s.Total != 0 || s.Passed != 0 {
			t.Fatalf("%s summary was recorded: %+v", id, s)
		}
	}
	// A run without tests still records its CI facts.
	upload("none", `{"stats":{"total":0},"ci":{"commitSha":"abc"}}`)
	if m := mustRun(t, h, "none").Metadata; m.CommitSHA != "abc" {
		t.Fatalf("empty run lost its commit: %+v", m)
	}
	upload("max", `{"stats":{"total":100000000,"passed":100000000}}`)
	if s := mustRun(t, h, "max").Summary; s.Total != 100000000 {
		t.Fatalf("summary at the test limit: %+v", s)
	}
}

// A completion whose Storage call failed stays retryable, and the retry completes the report.
func TestCompletionRetriesAfterStorageFailure(t *testing.T) {
	h, f, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "retry")
	complete := func() *httptest.ResponseRecorder {
		return request(h.Reports(), "POST", "/api/reports/retry/complete", token, []byte(`{"historyPoint":{"n":1}}`))
	}
	f.mu.Lock()
	f.failComplete = true
	f.mu.Unlock()
	rejected(t, "completion during outage", complete(), http.StatusBadGateway, "retry safely")
	run := mustRun(t, h, "retry")
	if run.State != model.StateCompleting || run.PublicationError != publication.MsgCompletionFailed {
		t.Fatalf("failed completion: state %s error %q", run.State, run.PublicationError)
	}
	rejected(t, "changed payload", request(h.Reports(), "POST", "/api/reports/retry/complete", token, []byte(`{"historyPoint":{"n":2}}`)),
		http.StatusConflict, "completion payload cannot change")
	f.mu.Lock()
	f.failComplete = false
	f.mu.Unlock()
	if w := complete(); w.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	if state := mustRun(t, h, "retry").State; state != model.StateReady {
		t.Fatalf("state after retry: %s", state)
	}
}
