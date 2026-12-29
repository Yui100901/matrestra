package app

import (
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Keep the normal invalid_input response. No user data, dependency errors
// or IDs may be used as a validation label.
type invalidCheck string

const (
	invalidBinding    invalidCheck = "binding"
	invalidInputs     invalidCheck = "template_inputs"
	invalidOutputs    invalidCheck = "template_outputs"
	missingFlowTarget invalidCheck = "flow_target"
	invalidGraph      invalidCheck = "graph_contract"
)

func (invalidCheck) Error() string { return access.ErrInvalid.Error() }
func (invalidCheck) Unwrap() error { return access.ErrInvalid }

// PreviewCheck only reports checks reached after authorizing the proposed
// change. In particular, publish also revalidates the stored binding under
// its original actor before checking the publisher's grants.
func PreviewCheck(c api.SceneChange, err error) string {
	var check invalidCheck
	if !errors.As(err, &check) {
		return ""
	}
	switch check {
	case invalidBinding:
		if c.Action == "bind" && c.Instance != nil && c.Instance.ID != "" {
			return string(check)
		}
	case invalidInputs, invalidOutputs, missingFlowTarget, invalidGraph:
		if c.Action == "publish" && c.Operation != nil && c.Operation.Kind == "flow" {
			return string(check)
		}
	}
	return ""
}
