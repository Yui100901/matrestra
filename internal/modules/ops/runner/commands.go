package runner

import (
	"bytes"
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

type commandPolicy struct {
	Args        []string `json:"args"`
	Description string   `json:"description"`
	ReadOnly    bool     `json:"readOnly"`
	Timeout     int      `json:"timeoutSeconds"`
	Presets     []preset `json:"presets"`
}

type preset struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Args  []string `json:"args"`
}

func validArgs(args []string) bool {
	if len(args) == 0 || len(args) > 32 || !path.IsAbs(args[0]) || path.Clean(args[0]) != args[0] {
		return false
	}
	for _, arg := range args {
		if len(arg) > 512 || strings.ContainsAny(arg, "\x00\n\r") {
			return false
		}
	}
	return true
}

func label(v string) bool {
	return strings.TrimSpace(v) != "" && len(v) <= 256 && v == sanitize.Redact(v)
}

func (c *Config) extend(raw string) bool {
	var entries map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &entries) != nil || entries == nil {
		return false
	}
	for name, data := range entries {
		if !domain.ID.MatchString(name) || c.Commands[name] != nil {
			return false
		}
		if data[0] == '[' {
			var args []string
			if json.Unmarshal(data, &args) != nil || !validArgs(args) {
				return false
			}
			// Keep the old config digest for already frozen runs and plans.
			c.Commands[name] = args
			continue
		}
		var cmd commandPolicy
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if d.Decode(&cmd) != nil || !validArgs(cmd.Args) || !label(cmd.Description) ||
			cmd.Timeout < 0 || cmd.Timeout > 8 || len(cmd.Presets) > 32 {
			return false
		}
		if cmd.Timeout == 0 {
			cmd.Timeout = 8
		}
		seen := map[string]bool{}
		for _, p := range cmd.Presets {
			if !domain.ID.MatchString(p.ID) || seen[p.ID] || !label(p.Label) || len(p.Args) == 0 ||
				!validArgs(slices.Concat(cmd.Args, p.Args)) {
				return false
			}
			seen[p.ID] = true
		}
		if c.Policies == nil {
			c.Policies = make(map[string]commandPolicy)
		}
		c.Policies[name] = cmd
		c.Commands[name] = cmd.Args
	}
	return true
}

func (c Config) Catalog() []api.OpsCommand {
	builtin := map[string]string{
		"uptime": "查看运行时长和平均负载",
		"kernel": "查看系统名称和内核版本",
		"disk":   "查看根文件系统的空间用量",
	}
	out := []api.OpsCommand{}
	for _, id := range c.Names() {
		cmd := api.OpsCommand{ID: id, TimeoutSeconds: 8, Presets: []api.OpsCommandPreset{}}
		if info, ok := c.Policies[id]; ok {
			cmd.Description, cmd.ReadOnly, cmd.TimeoutSeconds = info.Description, info.ReadOnly, info.Timeout
			for _, v := range info.Presets {
				cmd.Presets = append(cmd.Presets, api.OpsCommandPreset{ID: v.ID, Label: v.Label})
			}
		} else if v, ok := builtin[id]; ok {
			cmd.Description, cmd.ReadOnly = v, true
		} else {
			cmd.Description = "管理员登记的固定命令，执行前请核对其影响"
		}
		out = append(out, cmd)
	}
	return out
}

func (c Config) arguments(name, presetID string) ([]string, int) {
	info, ok := c.Policies[name]
	if presetID == "" {
		if !ok {
			return c.Commands[name], 8
		}
		return info.Args, info.Timeout
	}
	for _, p := range info.Presets {
		if p.ID == presetID {
			return slices.Concat(info.Args, p.Args), info.Timeout
		}
	}
	return nil, 0
}
