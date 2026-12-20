package portal

import (
	"context"
	"net/http"
	"time"

	"allure-portal-hub/internal/httpjson"
)

// Health reports whether the registry database and Storage both answer.
func (p *Portal) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if p.store.DB.PingContext(ctx) != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if _, err := p.storage.JSON(ctx, http.MethodGet, "/api/ping", "", nil, nil); err != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "storage unavailable")
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"ok": true})
}
