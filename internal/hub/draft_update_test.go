package hub

import (
	"context"
	"testing"
)

func TestDraftNameUpdatesReachTheCatalog(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "rename-draft")
	if w := request(h.Reports(), "PUT", "/api/reports/rename-draft", token, []byte(`{"branch":"feature/one","name":"Updated build"}`)); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	r, err := h.Store.Run(context.Background(), "rename-draft")
	if err != nil || r.Name != "Updated build" {
		t.Fatal("draft update left stale catalog name", r.Name, err)
	}
	create(t, h, token, "rename-draft")
	r, err = h.Store.Run(context.Background(), "rename-draft")
	if err != nil || r.Name != "Build 42" {
		t.Fatal("native create/update left stale catalog name", r.Name, err)
	}
}
