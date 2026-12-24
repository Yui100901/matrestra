// Package runner maps reviewed operations to fixed argv and a confined
// file root. Neither the root nor an executable comes from an API request.
package runner

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

//go:embed invoke.py
var program string

type Config struct {
	Root      string
	Commands  map[string][]string
	Lifecycle bool
}

func New(root, extra string, lifecycle bool) (Config, error) {
	if root == "" {
		root = "/var/lib/matrestra/ops"
	}
	c := Config{Root: root, Lifecycle: lifecycle, Commands: map[string][]string{
		"uptime": {"/usr/bin/uptime"}, "kernel": {"/usr/bin/uname", "-sr"}, "disk": {"/usr/bin/df", "-Pk", "/"},
	}}
	invalid := errors.New("invalid operations policy")
	if path.Clean(root) != root || !strings.HasPrefix(root, "/") || !domain.Relative(strings.TrimPrefix(root, "/")) || strings.Count(root, "/") < 2 {
		return c, invalid
	}
	if extra != "" {
		var commands map[string][]string
		if json.Unmarshal([]byte(extra), &commands) != nil {
			return c, invalid
		}
		for name, argv := range commands {
			if !domain.ID.MatchString(name) || len(argv) == 0 || len(argv) > 32 || !path.IsAbs(argv[0]) || path.Clean(argv[0]) != argv[0] || c.Commands[name] != nil {
				return c, invalid
			}
			for _, arg := range argv {
				if len(arg) > 512 || strings.ContainsAny(arg, "\x00\n\r") {
					return c, invalid
				}
			}
			c.Commands[name] = argv
		}
	}
	return c, nil
}
func (c Config) Names() []string { return slices.Sorted(maps.Keys(c.Commands)) }
func (c Config) Version() string {
	raw, _ := json.Marshal(c)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
func (c Config) Invoke(client *ssh.Client, call app.Call) (api.OpsResult, error) {
	d := call.Definition
	request := struct {
		Kind, Root, Path, Content, Expected, Baseline string
		Check                                         bool
		Args                                          []string
	}{d.Kind, c.Root, d.Path, d.Content, call.Before, d.Baseline, call.Check, nil}
	switch d.Kind {
	case "read", "write":
		if !domain.Relative(d.Path) {
			return api.OpsResult{}, remote.ErrRemote
		}
	case "command":
		request.Args = c.Commands[d.Command]
		if len(request.Args) == 0 {
			return api.OpsResult{}, remote.ErrRemote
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
	err := remote.Python(client, program, request, &result)
	return result, err
}
