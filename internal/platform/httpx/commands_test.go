package httpx

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
)

func TestExecutorPreflightReply(t *testing.T) {
	for err, code := range map[error]string{preflight.ErrPlatform: "executor_platform", preflight.ErrBootstrap: "executor_start"} {
		w := httptest.NewRecorder()
		Reply(w, nil, fmt.Errorf("private connection detail: %w", err))
		var problem api.Problem
		if w.Code != 422 || json.Unmarshal(w.Body.Bytes(), &problem) != nil || problem.Code != code || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
