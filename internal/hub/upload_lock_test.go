package hub

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A client that is slow to send its file must not hold the publishing lock, and what changed
// while the body arrived (here: the token was revoked) must still be honored.
func TestSlowUploadDoesNotHoldPublishingLock(t *testing.T) {
	h, _, _ := testHub(t)
	scrape := publicationScrape(h)
	token := credential(t, h, "one")
	create(t, h, token, "slow-upload")

	upload := func(revoke bool) int {
		body, send := io.Pipe()
		r := httptest.NewRequest("PUT", "/api/reports/slow-upload/files?path=index.html", body)
		r.ContentLength = 4
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.Reports().ServeHTTP(w, r)
		}()
		if _, err := send.Write([]byte("ab")); err != nil { // the handler is now reading the body
			t.Fatal(err)
		}
		if !strings.Contains(scrape(), `allure_hub_uploads_in_flight{type="report"} 1`) {
			t.Error("staged upload missing from in-flight gauge")
		}
		locked := make(chan struct{})
		go func() {
			defer close(locked)
			defer h.Publication.Exclusive()()
			if revoke {
				if _, err := h.Store.DB.ExecContext(context.Background(), `DELETE FROM tokens`); err != nil {
					t.Error(err)
				}
			}
		}()
		select {
		case <-locked:
		case <-time.After(5 * time.Second):
			t.Fatal("an unfinished upload held the publishing lock")
		}
		if _, err := send.Write([]byte("cd")); err != nil {
			t.Fatal(err)
		}
		_ = send.Close()
		<-done
		return w.Code
	}
	if code := upload(false); code != http.StatusOK {
		t.Fatalf("slow upload: %d", code)
	}
	if code := upload(true); code != http.StatusUnauthorized {
		t.Fatalf("upload finished after its token was revoked: %d", code)
	}
	if !strings.Contains(scrape(), `allure_hub_uploads_in_flight{type="report"} 0`) {
		t.Error("revoked upload left in-flight gauge set")
	}
}
