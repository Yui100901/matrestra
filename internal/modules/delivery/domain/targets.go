package domain

import (
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

// Host is server policy, never accepted as part of a project change.
// A fingerprint has one classification and one canonical root across spaces.
type Host struct {
	Space       string `json:"space"`
	Fingerprint string `json:"fingerprint"`
	User        string `json:"user"`
	Root        string `json:"root"`
	Stage       string `json:"stage"`
	Revision    int64  `json:"revision"`
	Probe       string `json:"probe"`
}

var managedPath = regexp.MustCompile(`^/[a-zA-Z0-9_-]+(?:/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)+$`)

func Hosts(raw string, builders []Builder) ([]Host, error) {
	if raw == "" {
		return nil, nil
	}
	var hosts []Host
	invalid := errors.New("invalid deployment host policy")
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || d.Decode(&hosts) != nil || hosts == nil {
		return nil, invalid
	}
	for i, v := range hosts {
		if v.Space == "" || !fingerprint.MatchString(v.Fingerprint) || !unixUser.MatchString(v.User) || v.User == "root" ||
			!managedPath.MatchString(v.Root) || len(v.Root) > 256 || !slices.Contains([]string{"test", "production"}, v.Stage) || v.Revision < 1 ||
			(v.Probe != "" && (!managedPath.MatchString(v.Probe) || strings.HasPrefix(v.Probe, v.Root+"/"))) || v.Stage == "production" && v.Probe == "" {
			return nil, invalid
		}
		for _, other := range hosts[:i] {
			if v.Fingerprint == other.Fingerprint && (v.Space == other.Space || v.Stage != other.Stage || v.Root != other.Root || v.Probe != other.Probe || v.Revision != other.Revision || v.User != other.User) {
				return nil, invalid
			}
		}
		for _, builder := range builders {
			if v.Fingerprint == builder.Fingerprint {
				return nil, invalid
			}
		}
	}
	return hosts, nil
}
func (v Host) Target(c api.DeployConfig, b api.SSHBinding) api.DeployTarget {
	return api.DeployTarget{DeployConfig: c, Stage: v.Stage, Path: path.Join(v.Root, c.Service), Fingerprint: v.Fingerprint, PolicyRevision: v.Revision, CredentialVersion: b.Version, Probe: v.Probe != ""}
}
func Physical(v api.DeployTarget) string { return digest([]byte(v.Fingerprint + "\x00" + v.Path)) }
func ValidTarget(c api.DeployConfig) bool {
	return (c.ID == "" && c.Revision == 0 || objectID.MatchString(c.ID) && c.Revision > 0) && c.ProjectID != "" && c.Machine.ProjectID == c.ProjectID &&
		c.Machine.Purpose == "AUTOMATE" && c.Machine.Field == "summary" && Alias(c.Service) && strings.TrimSpace(c.Name) != "" && utf8.RuneCountInString(c.Name) <= 100 && !strings.ContainsAny(c.Name, "\x00\r\n") && !secret.MatchString(c.Name)
}

func Expected(id string, v api.Artifact) api.DeployBaseline {
	return api.DeployBaseline{Platform: v.Platform, Slot: id, Kind: v.Product.Kind, Digest: v.Digest, Executable: v.Executable}
}

func Deploy() api.StepSpec {
	return api.StepSpec{Provider: "delivery", Type: "delivery.deploy", Version: 1, Title: "测试机部署", Timeout: 300, Recovery: "query",
		Permissions: []string{"delivery.deploy", "delivery.artifacts", "projects.automate", "ssh.use"},
		Inputs:      []api.GraphPort{{Name: "target", Label: "部署目标标识@修订", Kind: "text", Required: true}, {Name: "artifact", Label: "所选产物", Kind: "artifact", Required: true}},
		Outputs:     []api.GraphPort{{Name: "deployment", Label: "部署记录", Kind: "text", Required: true}}}
}
