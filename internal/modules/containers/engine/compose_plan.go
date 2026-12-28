package engine

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// ComposePlan is private execution input, never a public operation summary.
// Previous comes from the application's last verified receipt for this project,
// stack and engine. Labels alone are not authority to switch an old container.
type ComposePlan struct {
	Project, Stack, Operation, RuntimeUser string
	Services                               []ComposeService
	Previous                               []ComposeInstance
}

// Services are already in dependency order. Image must be the full immutable
// image ID on the selected server. Launch syntax applies to the three lists.
type ComposeService struct {
	Name, Container, Image      string
	NetworkMode                 string
	ReadOnly                    bool
	Depends                     map[string]string
	Ports, Volumes, Environment []string
}

type ComposeInstance struct {
	Service, Name, ID, Image, Operation, Configuration, Health string
}

type ComposeReceipt struct {
	Instances     []ComposeInstance
	Configuration string
}

// ErrComposeUncertain requires read-only reconciliation. Retrying mutations
// automatically could replay a switch that was committed by a remote daemon.
var ErrComposeUncertain = errors.New("compose outcome requires verification")

var (
	composeProject = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,119}$")
	composeStack   = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,47}$")
	composeKey     = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$")
	composeUser    = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31}(:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31})?$")
)

func (s ComposeService) name(stack string) string {
	if s.Container != "" {
		return s.Container
	}
	return stack + "-" + s.Name + "-1"
}

func (s ComposeService) launch() Launch {
	return Launch{Start: true, Ports: s.Ports, Volumes: s.Volumes, Environment: s.Environment}
}

// Digest identifies the intended deployment, not its invocation or predecessor.
func (p ComposePlan) Digest() string {
	services := slices.Clone(p.Services)
	for i, s := range services {
		v := &services[i]
		v.Container = s.name(p.Stack)
		if v.NetworkMode == "" {
			v.NetworkMode = "bridge"
		}
		if len(s.Depends) == 0 {
			v.Depends = nil
		}
		if len(s.Volumes) == 0 {
			v.Volumes = nil
		}
		if len(s.Environment) == 0 {
			v.Environment = nil
		}
		if len(s.Ports) == 0 {
			v.Ports = nil
		}
	}
	return fingerprint([]any{"compose-v1", p.Project, p.Stack, p.RuntimeUser, services})
}

func (p ComposePlan) Valid() bool {
	if !composeProject.MatchString(p.Project) || !composeStack.MatchString(p.Stack) || !operation.MatchString(p.Operation) ||
		p.RuntimeUser != "" && !composeUser.MatchString(p.RuntimeUser) || len(p.Services) == 0 || len(p.Services) > 16 || len(p.Previous) > len(p.Services) {
		return false
	}
	names, keys, ports := map[string]bool{}, map[string]string{}, map[string]bool{}
	aliases := map[string]string{}
	bytes := 0
	for _, s := range p.Services {
		name := s.name(p.Stack)
		if !composeKey.MatchString(s.Name) || keys[s.Name] != "" || names[name] || !domain.Name.MatchString(name) || domain.ContainerID.MatchString(name) ||
			s.NetworkMode != "" && s.NetworkMode != "bridge" && s.NetworkMode != "none" || s.NetworkMode == "none" && len(s.Ports) > 0 ||
			strings.HasPrefix(name, "matrestra-compose-") || !domain.Digest(s.Image) || !s.launch().Valid() {
			return false
		}
		for dep, condition := range s.Depends {
			if keys[dep] == "" || condition != "service_started" && condition != "service_healthy" {
				return false
			}
		}
		// A custom container name is also visible through Docker DNS. It
		// cannot shadow another service alias on the shared stack network.
		if s.NetworkMode != "none" {
			for _, alias := range []string{s.Name, name} {
				key := strings.TrimSuffix(strings.ToLower(alias), ".")
				if aliases[key] != "" && aliases[key] != s.Name {
					return false
				}
				aliases[key] = s.Name
			}
		}
		for _, line := range s.Ports {
			key, b, _ := splitPort(line)
			_, proto, _ := strings.Cut(key, "/")
			socket := b.HostPort + "/" + proto
			if ports[socket] {
				return false
			}
			ports[socket] = true
		}
		for _, line := range s.Environment {
			bytes += len(line)
			if !utf8.ValidString(line) || bytes > 128<<10 {
				return false
			}
		}
		for _, line := range s.Volumes {
			if !utf8.ValidString(line) {
				return false
			}
		}
		keys[s.Name], names[name] = name, true
	}
	ids := map[string]bool{}
	for _, v := range p.Previous {
		if keys[v.Service] == "" || keys[v.Service] != v.Name || ids[v.ID] || !domain.ContainerID.MatchString(v.ID) ||
			!domain.Digest(v.Image) || !domain.Digest(v.Configuration) || !operation.MatchString(v.Operation) ||
			v.Health != "healthy" && v.Health != "running" {
			return false
		}
		delete(keys, v.Service)
		ids[v.ID] = true
	}
	return true
}
