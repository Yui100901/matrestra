// Package runner maps reviewed operations to fixed argv and a confined
// file root. Only policy administrators can configure executables and roots.
package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/remote/operations"
)

type Config struct {
	Root      string
	Commands  map[string][]string
	Lifecycle bool
	Policies  map[string]commandPolicy `json:",omitempty"`
}

func New(root, extra string, lifecycle bool) (Config, error) {
	if root == "" {
		root = "/var/lib/matrestra/ops"
	}
	c := Config{Root: root, Lifecycle: lifecycle, Commands: builtins()}
	invalid := errors.New("invalid operations policy")
	if !constraints.ValidRoot(root) {
		return c, invalid
	}
	if extra != "" && !c.extend(extra) {
		return c, invalid
	}
	return c, nil
}
func (c Config) Names() []string { return slices.Sorted(maps.Keys(c.Commands)) }
func (c Config) Version() string {
	raw, _ := json.Marshal(c)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
func (c Config) Invoke(client remote.Session, call app.Call) (api.OpsResult, error) {
	d := call.Definition
	p := call.Policy
	if p.Revision > 0 {
		if p.Root != "" {
			if !constraints.ValidRoot(p.Root) {
				return api.OpsResult{}, remote.ErrRemote
			}
			c.Root = p.Root
		}
		c.Lifecycle = p.Lifecycle
	}
	request := wire.Request{
		Kind: d.Kind, Root: c.Root, Path: d.Path, Content: d.Content, Expected: call.Before,
		Baseline: d.Baseline, Check: call.Check, Timeout: 8,
	}
	switch d.Kind {
	case "read", "write":
		if d.RestoreRun != "" {
			if d.Kind != "write" || !constraints.ID.MatchString(d.RestoreRun) || call.RestoreDigest == "" || d.Baseline == "" || d.Content != "" {
				return api.OpsResult{}, remote.ErrRemote
			}
			request.RestoreRun, request.RestoreDigest = d.RestoreRun, call.RestoreDigest
		} else if d.Kind == "write" {
			if !constraints.ValidFile(d.Content, d.Validation) {
				return api.OpsResult{}, remote.ErrRemote
			}
			request.Validation, request.ContentDigest = d.Validation, constraints.FileDigest(d.Content)
			if !call.Check {
				request.BackupRun = call.RunID
			}
		}
		if !constraints.Relative(d.Path) {
			return api.OpsResult{}, remote.ErrRemote
		}
	case "command":
		request.Args, request.Timeout = c.arguments(d.Command, d.Preset)
		if p.Revision > 0 && len(p.Args) > 0 {
			request.Args, request.Timeout = p.Args, p.Timeout
		}
		if !constraints.ValidArgs(request.Args) || request.Timeout < 1 || request.Timeout > 8 {
			return api.OpsResult{}, remote.ErrRemote
		}
		if call.ReloadPath != "" {
			if call.Progress != nil || !constraints.Relative(call.ReloadPath) || call.Before != "missing" && !constraints.ValidDigest(call.Before) {
				return api.OpsResult{}, remote.ErrRemote
			}
			request.ReloadPath = call.ReloadPath
		} else if call.Progress != nil && !call.Check {
			return streamCommand(client, request, call.Progress)
		} else if simple(d.Command, d.Preset, request.Args, request.Timeout) {
			result, err := diagnose(client, d.Command, call.Check)
			if err != remote.ErrUnavailable {
				return result, err
			}
		}
	case "restart", "offline":
		if !c.Lifecycle {
			return api.OpsResult{}, remote.ErrRemote
		}
		action := "reboot"
		if d.Kind == "offline" {
			action = "poweroff"
		}
		request.Args = []string{"/usr/bin/systemctl", "--no-block", action}
	default:
		return api.OpsResult{}, remote.ErrRemote
	}
	var result api.OpsResult
	err := operations.Invoke(client, "ops", request, &result)
	return result, err
}
