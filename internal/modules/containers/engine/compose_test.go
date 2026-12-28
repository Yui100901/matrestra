package engine

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestComposePlanAndRestrictions(t *testing.T) {
	_, p := newComposeLab(t)
	if !p.Valid() || !domain.Digest(p.Digest()) {
		t.Fatal("valid plan blocked")
	}
	clone := func() ComposePlan {
		raw, _ := json.Marshal(p)
		var plan ComposePlan
		if json.Unmarshal(raw, &plan) != nil {
			t.Fatal("fixture")
		}
		return plan
	}
	for i, modify := range []func(*ComposePlan){
		func(v *ComposePlan) { v.Project = "" },
		func(v *ComposePlan) { v.Stack = "../socket" },
		func(v *ComposePlan) { v.Operation = "unbound" },
		func(v *ComposePlan) { v.RuntimeUser = "root --privileged" },
		func(v *ComposePlan) { v.Services[0].Image = "team/db:latest" },
		func(v *ComposePlan) { v.Services[0].Volumes = []string{"/:/root:rw"} },
		func(v *ComposePlan) { v.Services[0].Volumes = []string{"local:/sys:rw"} },
		func(v *ComposePlan) { v.Services[0].Ports = []string{"8888:53"} },
		func(v *ComposePlan) { v.Services[0].Environment = []string{"A=1", "A=2"} },
		func(v *ComposePlan) { v.Services[0].Environment = []string{"A=1\nB=two"} },
		func(v *ComposePlan) { v.Services[0].NetworkMode = "host" },
		func(v *ComposePlan) { v.Services[1].NetworkMode = "none" },
		func(v *ComposePlan) { v.Services[1].Name = "db" },
		func(v *ComposePlan) { v.Services[0].Container = "sample-web-1" },
		func(v *ComposePlan) { v.Services[0].Container = "WEB" },
		func(v *ComposePlan) { v.Services[1].Depends["db"] = "service_completed_successfully" },
		func(v *ComposePlan) { v.Services[0].Depends = map[string]string{"web": "service_started"} },
		func(v *ComposePlan) { v.Previous = []ComposeInstance{{Service: "db"}} },
	} {
		next := clone()
		modify(&next)
		if next.Valid() {
			t.Fatal("unsafe plan", i)
		}
	}
	for i, modify := range []func(*ComposePlan){
		func(v *ComposePlan) { v.Project = "other" },
		func(v *ComposePlan) { v.RuntimeUser = "other" },
		func(v *ComposePlan) { v.Services[0].ReadOnly = true },
		func(v *ComposePlan) { v.Services[0].Environment[0] = "SETTING=new" },
		func(v *ComposePlan) { v.Services[1].Depends["db"] = "service_started" },
		func(v *ComposePlan) { v.Services[0].NetworkMode = "none" },
		func(v *ComposePlan) { v.Services[1].Name = "other" },
	} {
		next := clone()
		modify(&next)
		if !next.Valid() || next.Digest() == p.Digest() {
			t.Fatal("digest omission", i)
		}
	}
	next := clone()
	next.Operation = strings.Repeat("B", 26)
	next.Previous = []ComposeInstance{{ID: "old"}}
	next.Services[0].NetworkMode = "bridge"
	next.Services[0].Depends = map[string]string{}
	next.Services[0].Container = "sample-db-1"
	if next.Digest() != p.Digest() {
		t.Fatal("invocation metadata changed digest")
	}
}

func (f *composeLab) apply(p ComposePlan) ComposeReceipt {
	f.t.Helper()
	v, err := f.c.Compose(f.t.Context(), p, false)
	if err != nil || len(v.Instances) != len(p.Services) || v.Configuration != p.Digest() {
		f.t.Fatalf("apply %v, writes %v", err, f.writes)
	}
	data, _ := json.Marshal(v)
	if strings.Contains(string(data), "private-value") {
		f.t.Fatal("private environment in receipt")
	}
	for _, row := range v.Instances {
		if row.Operation != p.Operation || !domain.ContainerID.MatchString(row.ID) || !domain.Digest(row.Configuration) {
			f.t.Fatal("invalid receipt")
		}
	}
	return v
}

func TestComposeCreateLookupAndUpgrade(t *testing.T) {
	f, p := newComposeLab(t)
	delete(f.volumes, "owned-data")
	f.network = composeNetwork{}
	p.Services[0].ReadOnly = true
	first := f.apply(p)
	if !slices.Equal(f.writes, []string{"network", "volume", "create:db:A", "create:web:A", "rename:db:A", "start:db:A", "rename:web:A", "start:web:A"}) {
		t.Fatal(f.writes)
	}
	db, web := first.Instances[0], first.Instances[1]
	if db.Health != "healthy" || !f.live[db.ID].HostConfig.ReadonlyRootfs || f.live[web.ID].HostConfig.PortBindings["8080/tcp"][0].HostIP != "127.0.0.1" {
		t.Fatal("launch constraints")
	}
	f.writes = nil
	for _, lookup := range []bool{true, false} {
		v, err := f.c.Compose(t.Context(), p, lookup)
		if err != nil || !reflect.DeepEqual(v, first) || len(f.writes) > 0 {
			t.Fatal("replayed invocation", err, f.writes)
		}
	}
	p.Operation = strings.Repeat("B", 26)
	if _, err := f.c.Compose(t.Context(), p, false); err == nil || len(f.writes) > 0 {
		t.Fatal("adopted labels without a receipt")
	}
	p.Previous = first.Instances
	p.Services[1].Image = domain.Sum([]byte("second image"))
	current := f.network
	for _, kind := range []string{"missing network", "replaced network", "missing volume"} {
		switch kind {
		case "missing network":
			f.network = composeNetwork{}
		case "replaced network":
			f.network.ID = strings.Repeat("f", 64)
		case "missing volume":
			f.omitVolume = true
		}
		if _, err := f.c.Compose(t.Context(), p, false); err == nil || len(f.writes) != 0 {
			t.Fatal("mutated inconsistent inventory", kind, err, f.writes)
		}
		f.network, f.omitVolume = current, false
	}
	second := f.apply(p)
	if len(f.live) != 2 || f.live[db.ID] != nil || f.live[web.ID] != nil || len(f.volumes) != 1 || len(f.network.Containers) != 2 {
		t.Fatal("cleanup")
	}
	if !slices.Equal(f.writes[len(f.writes)-3:], []string{"start:web:B", "delete:web:A", "delete:db:A"}) {
		t.Fatal("premature cleanup", f.writes)
	}
	f.writes = nil
	v, err := f.c.Compose(t.Context(), p, true)
	if err != nil || !reflect.DeepEqual(v, second) || len(f.writes) != 0 {
		t.Fatal("could not reconcile full upgrade", err)
	}
}

func TestComposeRollbackInDependencyOrder(t *testing.T) {
	f, p := newComposeLab(t)
	before := f.apply(p)
	p.Previous = before.Instances
	p.Operation = strings.Repeat("B", 26)
	p.Services[1].Image = domain.Sum([]byte("failing release"))
	f.writes = nil
	f.badHealth = "sample-web-1"
	v, err := f.c.Compose(t.Context(), p, false)
	if !errors.Is(err, ErrRestored) || len(v.Instances) != 2 || len(f.live) != 2 || len(f.volumes) != 1 {
		t.Fatalf("rollback: %v, %v", err, f.writes)
	}
	expected := []string{"stop:web:B", "delete:web:B", "rename:web:A", "stop:db:B", "delete:db:B", "rename:db:A", "start:db:A", "start:web:A"}
	if !slices.Equal(f.writes[len(f.writes)-len(expected):], expected) {
		t.Fatal("wrong rollback order", f.writes)
	}
	for i, recovered := range v.Instances {
		previous := p.Previous[i]
		if recovered.ID != previous.ID || recovered.Operation != previous.Operation || recovered.Health != "healthy" || recovered.Configuration == previous.Configuration {
			t.Fatal("did not refresh previous receipt")
		}
	}
	f.writes = nil
	if _, err = f.c.Compose(t.Context(), p, false); err == nil || len(f.writes) > 0 {
		t.Fatal("accepted stale process generation")
	}
	p.Operation = strings.Repeat("C", 26)
	p.Previous = v.Instances
	f.apply(p)
}

func TestComposeOwnershipAndGeneration(t *testing.T) {
	f, p := newComposeLab(t)
	p.Services = p.Services[:1]
	p.Services[0].NetworkMode = "none"
	f.noCheck = true
	v := f.apply(p)
	if v.Instances[0].Health != "running" {
		t.Fatal("unverified health")
	}
	x := f.live[v.Instances[0].ID]
	p.Operation = strings.Repeat("B", 26)
	p.Previous = v.Instances
	f.writes = nil
	blocked := func() {
		t.Helper()
		if _, err := f.c.Compose(t.Context(), p, false); err == nil || len(f.writes) != 0 {
			t.Fatal("replaced an unmanaged or changed process", err, f.writes)
		}
	}
	x.Config.Labels[composeProjectLabel] = "other"
	blocked()
	x.Config.Labels[composeProjectLabel] = p.Project
	old := x.State.StartedAt
	x.State.StartedAt = f.now()
	blocked()
	x.State.StartedAt = old
	x.Config.Env = []string{"SETTING=changed"}
	blocked()
	x.Config.Env = p.Services[0].Environment
	x.HostConfig.Privileged = true
	blocked()
	x.HostConfig.Privileged = false
	clone := *x
	clone.ID, clone.Name = strings.Repeat("9", 64), "outsider"
	f.live[clone.ID] = &clone
	blocked()
	delete(f.live, clone.ID)
	x.State.Status = "exited"
	blocked()
}

func TestComposeRefusesForeignResourcesBeforeMutation(t *testing.T) {
	for _, kind := range []string{"network", "volume", "mount", "attached", "binding", "missing-health", "lookup", "denied"} {
		t.Run(kind, func(t *testing.T) {
			f, p := newComposeLab(t)
			switch kind {
			case "network":
				f.network.Labels[composeProjectLabel] = "other"
			case "volume":
				f.volumes["owned-data"].Labels[composeStackLabel] = "other"
			case "attached":
				f.network.Containers[strings.Repeat("e", 64)] = json.RawMessage("{}")
			case "binding":
				v := f.volumes["owned-data"]
				v.Options = map[string]string{"device": "/etc", "o": "bind"}
				f.volumes[v.Name] = v
			case "mount":
				id := strings.Repeat("a", 64)
				f.live[id] = &container{ID: id, Name: "stranger", Image: p.Services[0].Image, State: state{Status: "exited"}, Mounts: []mounted{{Type: "bind", Source: "/test/owned-data"}}}
			case "missing-health":
				f.noCheck = true
			case "lookup":
				f.network = composeNetwork{}
				delete(f.volumes, "owned-data")
			case "denied":
				f.denied = true
			}
			if _, err := f.c.Compose(t.Context(), p, kind == "lookup"); err == nil || len(f.writes) > 0 {
				t.Fatal("unsafe request", err, f.writes)
			}
		})
	}
}

func TestComposeUncertainEffectsNeverReplay(t *testing.T) {
	for _, kind := range []string{"create", "guard", "connection", "cleanup", "tamper"} {
		t.Run(kind, func(t *testing.T) {
			f, p := newComposeLab(t)
			p.Services = p.Services[:1]
			if kind == "cleanup" {
				p.Previous = f.apply(p).Instances
				p.Operation = strings.Repeat("B", 26)
			}
			f.writes = nil
			f.after = func(action string, x *container) bool {
				switch kind {
				case "create":
					return action == "create"
				case "guard":
					f.denied = true
				case "connection":
					if action == "start" {
						f.lost = true
						return true
					}
				case "cleanup":
					return action == "delete"
				case "tamper":
					x.Config.Labels[ownerKey] = strings.Repeat("V", 26)
				}
				return false
			}
			if _, err := f.c.Compose(t.Context(), p, false); !errors.Is(err, ErrComposeUncertain) {
				t.Fatal("wrong result", err, f.writes)
			}
			writes := len(f.writes)
			if kind != "cleanup" && kind != "connection" && writes != 1 {
				t.Fatal("mutated unverified candidate", f.writes)
			}
			f.denied, f.lost = false, false
			_, err := f.c.Compose(t.Context(), p, true)
			completed := kind == "cleanup" || kind == "connection"
			if (err == nil) != completed || len(f.writes) != writes {
				t.Fatal("lookup replayed or confused partial state", err, f.writes)
			}
		})
	}
}
