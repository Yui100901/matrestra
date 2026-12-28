package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

type composeNetwork struct {
	ID, Name, Scope, Driver       string
	Internal, Ingress, ConfigOnly bool
	Labels, Options               map[string]string
	Containers                    map[string]json.RawMessage
}

type composeEndpoint struct {
	NetworkID string
	Aliases   []string
}

type composeEndpoints struct {
	EndpointsConfig map[string]composeEndpoint
}

type composeLaunch struct {
	launchRequest
	NetworkingConfig *composeEndpoints `json:",omitempty"`
}

func (p ComposePlan) NetworkName() string {
	project := strings.TrimPrefix(fingerprint(p.Project), "sha256:")
	return "matrestra-" + project[:16] + "-" + p.Stack + "-default"
}

func (p ComposePlan) manages(labels map[string]string) bool {
	return labels[composeManagerLabel] == "1" && labels[composeProjectLabel] == p.Project && labels[composeStackLabel] == p.Stack
}

func (p ComposePlan) reservation() map[string]string {
	return map[string]string{composeManagerLabel: "1", composeProjectLabel: p.Project, composeStackLabel: p.Stack,
		ownerKey: p.Operation, "io.matrestra.reservation": rand.Text()}
}

func (r *composeRun) networkState(ctx context.Context, allowed map[string]bool) (composeNetwork, error) {
	var n composeNetwork
	name := r.plan.NetworkName()
	if err := r.client.read(ctx, "/networks/"+name, &n); err != nil {
		return n, err
	}
	if n.Name != name || !domain.ContainerID.MatchString(n.ID) || n.Driver != "bridge" || n.Scope != "local" ||
		n.Ingress || n.ConfigOnly || n.Internal || len(n.Options) > 0 || !r.plan.manages(n.Labels) ||
		r.network != "" && r.network != n.ID {
		return n, ErrConflict
	}
	for id := range n.Containers {
		if !allowed[id] {
			return n, ErrConflict
		}
	}
	return n, nil
}

func (r *composeRun) createNetwork(ctx context.Context, ids map[string]bool) error {
	labels := r.plan.reservation()
	labels["com.docker.compose.network"] = "default"
	request := struct {
		Name, Driver string
		Labels       map[string]string
	}{r.plan.NetworkName(), "bridge", labels}
	var reply struct{ ID string }
	if r.client.change(ctx, "POST", "/networks/create", request, &reply) != nil || !domain.ContainerID.MatchString(reply.ID) {
		return ErrComposeUncertain
	}
	n, err := r.networkState(ctx, ids)
	if err != nil || n.ID != reply.ID || n.Labels["io.matrestra.reservation"] != labels["io.matrestra.reservation"] {
		return ErrComposeUncertain
	}
	r.network = n.ID
	return nil
}

func (r *composeRun) createVolume(ctx context.Context, name string) error {
	labels := r.plan.reservation()
	labels["com.docker.compose.volume"] = name
	request := struct {
		Name, Driver string
		Labels       map[string]string
	}{name, "local", labels}
	var v volume
	// Docker returns a pre-existing volume on a concurrent create. Do not
	// adopt it even if its other metadata appears compatible.
	if r.client.change(ctx, "POST", "/volumes/create", request, &v) != nil || v.Name != name || !v.local() ||
		!r.plan.manages(v.Labels) || v.Labels["io.matrestra.reservation"] != labels["io.matrestra.reservation"] {
		return ErrComposeUncertain
	}
	r.volumes[name] = fingerprint(v.normalized())
	return nil
}

func (r *composeRun) ids() map[string]bool {
	ids := map[string]bool{}
	for _, s := range r.steps {
		if s.id != "" {
			ids[s.id] = true
		}
		if s.old.ID != "" {
			ids[s.old.ID] = true
		}
	}
	return ids
}

// Check every existing resource before creating any. Never adopt another
// stack's containers or volumes, even stopped or read-only consumers. Keep
// newly created persistent resources on failure; rollback never erases data.
func (r *composeRun) resources(ctx context.Context, create bool) error {
	ids := r.ids()
	names := map[string]bool{}
	network := false
	for _, s := range r.steps {
		if s.spec.NetworkMode != "none" || s.old.ID != "" && s.old.HostConfig.NetworkMode != "none" {
			network = true
		}
		for _, line := range s.spec.Volumes {
			name, _, _ := strings.Cut(line, ":")
			names[name] = true
		}
		for _, m := range s.old.Mounts {
			names[m.Name] = true
		}
	}
	missingNetwork := false
	if network {
		n, err := r.networkState(ctx, ids)
		if err == ErrMissing && create && r.network == "" {
			missingNetwork = true
		} else if err != nil {
			return ErrConflict
		} else {
			r.network = n.ID
		}
	}
	var missing []string
	if len(names) > 0 {
		all, err := r.client.scan(ctx)
		if err != nil {
			return err
		}
		for name := range names {
			v, ok := all.volumes[name]
			if !ok && create && r.volumes[name] == "" {
				missing = append(missing, name)
				continue
			}
			if !ok || !v.local() || !r.plan.manages(v.Labels) {
				return ErrConflict
			}
			stamp := fingerprint(v)
			if previous := r.volumes[name]; previous != "" && previous != stamp {
				return ErrConflict
			}
			r.volumes[name] = stamp
			for _, x := range all.all {
				if ids[x.ID] {
					continue
				}
				for _, m := range x.Mounts {
					if related(m, v) {
						return ErrConflict
					}
				}
			}
		}
	}
	if missingNetwork {
		if err := r.createNetwork(ctx, ids); err != nil {
			return err
		}
	}
	slices.Sort(missing)
	for _, name := range missing {
		if err := r.createVolume(ctx, name); err != nil {
			return err
		}
	}
	if missingNetwork || len(missing) > 0 {
		if r.resources(ctx, false) != nil {
			return ErrComposeUncertain
		}
	}
	return nil
}

func (r *composeRun) start(ctx context.Context, v composeView) error {
	// A name could resolve to a different network or an additional user
	// could attach to a volume between staging and the switch.
	if len(v.Mounts) > 0 {
		if err := r.resources(ctx, false); err != nil {
			return err
		}
	} else if v.HostConfig.NetworkMode != "none" {
		if _, err := r.networkState(ctx, r.ids()); err != nil {
			return err
		}
	}
	return r.client.ensureStarted(ctx, v.container)
}

func (r *composeRun) requests(ctx context.Context) error {
	for _, s := range r.steps {
		q, stamp, err := r.client.launchSpec(ctx, s.target, s.spec.launch())
		if err != nil {
			return err
		}
		s.stamp = stamp
		svc := s.spec
		q.Labels[composeManagerLabel] = "1"
		q.Labels[composeProjectLabel] = r.plan.Project
		q.Labels[composeStackLabel] = r.plan.Stack
		q.Labels[composeServiceLabel] = svc.Name
		q.HostConfig.ReadonlyRootfs = svc.ReadOnly
		network := ""
		if svc.NetworkMode == "none" {
			q.HostConfig.NetworkMode = "none"
		} else {
			network = r.network
			q.HostConfig.NetworkMode = r.plan.NetworkName()
			s.request.NetworkingConfig = &composeEndpoints{EndpointsConfig: map[string]composeEndpoint{
				q.HostConfig.NetworkMode: {NetworkID: network, Aliases: []string{svc.Name}},
			}}
		}
		q.Labels[composeSpecLabel] = fingerprint([]any{r.digest, svc.Name, stamp, network})
		s.request.launchRequest = q
	}
	return nil
}
