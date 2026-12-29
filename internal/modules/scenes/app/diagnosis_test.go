package app

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestScenePreviewCheck(t *testing.T) {
	rebind := api.SceneChange{Action: "bind", Instance: &api.SceneInstance{ID: "example"}}
	flow := api.SceneChange{Action: "publish", Operation: &api.SceneOperation{Kind: "flow"}}
	for _, check := range []invalidCheck{invalidBinding, invalidInputs, invalidOutputs, missingFlowTarget, invalidGraph} {
		err := fmt.Errorf("wrapped: %w", check)
		if !errors.Is(err, access.ErrInvalid) || check.Error() != access.ErrInvalid.Error() {
			t.Fatal("validation changed the public error")
		}
		want, other := flow, rebind
		if check == invalidBinding {
			want, other = rebind, flow
		}
		if PreviewCheck(want, err) != string(check) {
			t.Errorf("missing %s", string(check))
		}
		for _, c := range []api.SceneChange{
			other, {}, {Action: "bind", Instance: &api.SceneInstance{}},
			{Action: "publish", Operation: &api.SceneOperation{Kind: "action"}},
		} {
			if PreviewCheck(c, err) != "" {
				t.Error("diagnostic outside the authorized change")
			}
		}
	}
	for _, err := range []error{nil, access.ErrDenied, access.ErrSession, access.ErrConflict, access.ErrInvalid, invalidCheck("private")} {
		if PreviewCheck(flow, err) != "" || PreviewCheck(rebind, err) != "" {
			t.Error("unexpected validation label")
		}
	}
}
