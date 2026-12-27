package domain

import (
	"path"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

type Host hostpolicy.Host

func Hosts(raw string, builders []Builder) ([]Host, error) {
	hosts, err := hostpolicy.Hosts(raw, builders)
	if err != nil {
		return nil, err
	}
	out := make([]Host, len(hosts))
	for i, h := range hosts {
		out[i] = Host(h)
	}
	return out, nil
}
func (v Host) Target(c api.DeployConfig, b api.SSHBinding) api.DeployTarget {
	return api.DeployTarget{DeployConfig: c, Stage: v.Stage, Path: path.Join(v.Root, c.Service), Fingerprint: v.Fingerprint, PolicyRevision: v.Revision, CredentialVersion: b.Version, Probe: v.Probe != ""}
}
func Physical(v api.DeployTarget) string { return digest([]byte(v.Fingerprint + "\x00" + v.Path)) }
func ValidTarget(c api.DeployConfig) bool {
	return (c.ID == "" && c.Revision == 0 || objectID.MatchString(c.ID) && c.Revision > 0) && c.ProjectID != "" && c.Machine.ProjectID == c.ProjectID &&
		c.Machine.Purpose == "AUTOMATE" && c.Machine.Field == "summary" && ValidService(c.Service, c.Name)
}

func ValidService(key, name string) bool {
	return Alias(key) && strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= 100 && !strings.ContainsAny(name, "\x00\r\n") && !secret.MatchString(name)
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
