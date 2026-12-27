package deliveryhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func TestCheckoutDiagnostic(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"projectId":"private","revision":1}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	w.Header().Set(httpx.RequestID, "request")
	checkout(func(context.Context, api.RepoRef) (api.RepoLock, error) {
		return api.RepoLock{ID: "private"}, gitstore.ErrArchive
	})(w, r)
	var v api.Problem
	if w.Code != 422 || strings.Contains(w.Body.String(), "private") || json.Unmarshal(w.Body.Bytes(), &v) != nil ||
		v.RequestID != "request" || v.Code != "source_store" {
		t.Fatal(w.Code, w.Body)
	}
}
