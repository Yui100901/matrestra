package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/Yui100901/matrestra/api"
)

var ErrInput = errors.New("invalid graph input")

// Execution stores just the mutable state. The execution plan is read from
// the immutable version, never from the draft or a caller's projection.
type Execution struct {
	RetryOf    *api.DeployRetryRef `json:"retryOf,omitempty"`
	Invocation string              `json:"invocation,omitempty"`
	Steps      []api.RunStep
}
type Dispatch struct {
	Node      api.GraphNode
	Step      api.StepSpec
	Iteration int
	Inputs    []api.GraphValue
	DueAt     int64
}
type Result struct {
	Status           string
	Outputs          []api.GraphValue
	Reason           string
	TemporaryFailure bool
}

const maxRetries = 3

// Backoff follows an accepted failure. Its attempt has already finished.
// A new iteration and job, never a new lease on the old job, own the retry.
func (x *Execution) Backoff(d Dispatch, res Result, now time.Time) (Dispatch, bool) {
	st := x.Step(d.Node.ID)
	if !res.TemporaryFailure || res.Status != "failed" || !d.Node.RetryExit75 ||
		d.Node.Type != "delivery.shell" || d.Node.Version != 1 || d.Iteration < 1 || d.Iteration > maxRetries ||
		st == nil || st.Status != "failed" || st.Iteration != d.Iteration || len(st.Selected) != 0 {
		return Dispatch{}, false
	}
	st.Status, st.Reason = "waiting", "retry_exit_75"
	st.DueAt = now.Add(time.Second << (d.Iteration - 1)).UnixMilli()
	st.Iteration++
	d.DueAt, d.Iteration = st.DueAt, st.Iteration
	return d, true
}

func ValueDigest(values []api.GraphValue) string {
	data, _ := json.Marshal(values)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func values(ports []api.GraphPort, given []api.GraphValue, source string) ([]api.GraphValue, error) {
	supplied := map[string]string{}
	fields := make(map[string]api.GraphPort, len(ports))
	for _, p := range ports {
		fields[p.Name] = p
	}
	for _, in := range given {
		p, ok := fields[in.Name]
		if _, dup := supplied[in.Name]; dup || !ok || p.Setting != nil || !ValidValue(p, in.Value) || source != "" && len(p.Overrides) > 0 && !slices.Contains(p.Overrides, source) {
			return nil, ErrInput
		}
		supplied[in.Name] = in.Value
	}
	out := []api.GraphValue{}
	for _, p := range ports {
		v, ok := supplied[p.Name]
		if !ok {
			if p.Default != nil {
				v = *p.Default
			} else if p.Required {
				return nil, ErrInput
			} else {
				continue
			}
		}
		out = append(out, api.GraphValue{Name: p.Name, Value: v})
	}
	return out, nil
}

func Entry(plan api.GraphPlan, id, source string, input []api.GraphValue) ([]api.GraphValue, error) {
	return BoundEntry(plan, id, source, input, nil)
}

// BoundEntry resolves pins on a private copy. The plan, its digest and the
// public graph contract only contain opaque references, never their values.
func BoundEntry(plan api.GraphPlan, id, source string, input []api.GraphValue, fixed map[api.SettingRef]string) ([]api.GraphValue, error) {
	for _, n := range plan.Draft.Nodes {
		if n.ID == id && n.Type == "engine.start" && slices.Contains(n.Sources, source) {
			ports := slices.Clone(n.Parameters)
			for i, p := range ports {
				if p.Setting == nil {
					continue
				}
				value, ok := fixed[*p.Setting]
				if !ok || !ValidSetting(p) || !ValidValue(p, value) {
					return nil, ErrInput
				}
				ports[i].Default = &value
			}
			return values(ports, input, source)
		}
	}
	return nil, ErrInput
}

func Begin(plan api.GraphPlan, id string, inputs []api.GraphValue) Execution {
	x := Execution{Steps: make([]api.RunStep, len(plan.Order))}
	for i, k := range plan.Order {
		st := api.RunStep{Node: k, Status: "pending", Selected: []int{}, Outputs: []api.GraphValue{}}
		if k == id {
			st.Status = "success"
			st.Outputs = inputs
			st.Iteration = 1
			for j, e := range plan.Draft.Edges {
				if e.From == k && e.When == "" {
					st.Selected = append(st.Selected, j)
				}
			}
		}
		x.Steps[i] = st
	}
	return x
}

func (x *Execution) Step(id string) *api.RunStep {
	for i := range x.Steps {
		if x.Steps[i].Node == id {
			return &x.Steps[i]
		}
	}
	return nil
}

func (x *Execution) resolve(n api.GraphNode, spec api.StepSpec) ([]api.GraphValue, error) {
	var given []api.GraphValue
	for _, in := range n.Inputs {
		if in.Value != nil {
			given = append(given, api.GraphValue{Name: in.Name, Value: *in.Value})
			continue
		}
		p := x.Step(in.From)
		if p == nil {
			return nil, ErrInput
		}
		for _, o := range p.Outputs {
			if o.Name == in.Port {
				given = append(given, api.GraphValue{Name: in.Name, Value: o.Value})
				break
			}
		}
	}
	fields := spec.Inputs
	if n.Type == "engine.end" {
		fields = n.Outputs
	}
	return values(fields, given, "")
}

func (x *Execution) Dispatch(plan api.GraphPlan, id string) (Dispatch, error) {
	var d Dispatch
	st := x.Step(id)
	if st == nil {
		return d, ErrInput
	}
	for _, n := range plan.Draft.Nodes {
		if n.ID != id {
			continue
		}
		for _, spec := range plan.Steps {
			if spec.Type == n.Type && spec.Version == n.Version {
				inputs, err := x.resolve(n, spec)
				return Dispatch{Node: n, Step: spec, Inputs: inputs, Iteration: st.Iteration, DueAt: st.DueAt}, err
			}
		}
	}
	return d, ErrInput
}

func calculate(d Dispatch) Result {
	out := Result{Status: "success", Outputs: []api.GraphValue{}}
	var v string
	switch d.Node.Type {
	case "engine.add", "engine.greater":
		a, _ := strconv.ParseFloat(d.Inputs[0].Value, 64)
		b, _ := strconv.ParseFloat(d.Inputs[1].Value, 64)
		if d.Node.Type == "engine.add" {
			v = strconv.FormatFloat(a+b, 'g', -1, 64)
		} else {
			v = strconv.FormatBool(a > b)
		}
	case "engine.concat":
		v = d.Inputs[0].Value + d.Inputs[1].Value
	case "engine.end":
		out.Outputs = d.Inputs
		return out
	default:
		return out
	}
	out.Outputs = []api.GraphValue{{Name: "value", Value: v}}
	return out
}

func (x *Execution) Accept(plan api.GraphPlan, d Dispatch, res Result) error {
	st := x.Step(d.Node.ID)
	if st == nil || st.Iteration != d.Iteration || !slices.Contains([]string{"running", "waiting"}, st.Status) {
		return ErrInput
	}
	if !slices.Contains([]string{"success", "partial", "failed", "timeout", "review"}, res.Status) {
		return ErrInput
	}
	st.Status = res.Status
	if d.Node.RetryExit75 {
		st.DueAt = 0
	}
	st.Reason = res.Reason
	st.Outputs = []api.GraphValue{}
	if st.Status == "success" {
		ports := d.Step.Outputs
		if d.Node.Type == "engine.end" {
			ports = d.Node.Outputs
		} else if d.Step.Type == "delivery.shell" {
			ports = slices.Clone(ports)
			for _, v := range res.Outputs {
				if p, ok := productOutput(d.Step, v.Name); ok {
					ports = append(ports, p)
				}
			}
		}
		outputs, err := values(ports, res.Outputs, "")
		if err != nil {
			st.Status = "failed"
			st.Reason = "invalid_output"
		} else {
			st.Outputs = outputs
		}
	}
	if x.RetryOf != nil {
		// The result belongs to a single deployment, never to its successors.
		return nil
	}
	if st.Status == "success" && st.Iteration < d.Node.Repeat {
		st.Status = "pending"
		st.DueAt = 0
		return nil
	}
	when := ""
	switch st.Status {
	case "success":
		if d.Node.Type == "engine.branch" || d.Node.Type == "engine.switch" {
			when = d.Inputs[0].Value
			if d.Node.Type == "engine.switch" && !slices.ContainsFunc(plan.Draft.Edges, func(e api.GraphEdge) bool { return e.From == st.Node && e.When == when }) {
				when = "default"
			}
		}
	case "partial":
		when = "partial"
	case "failed":
		if !d.Node.Continue {
			return nil
		}
	default:
		return nil
	}
	for i, e := range plan.Draft.Edges {
		if e.From == st.Node && e.When == when {
			st.Selected = append(st.Selected, i)
		}
	}
	return nil
}

// Skip unreachable parents, wait for unfinished ones, and never let a
// non-continuable failure disappear into a successful parallel branch.
func (x *Execution) ready(plan api.GraphPlan, id string) (wait, selected bool) {
	for i, e := range plan.Draft.Edges {
		if e.To != id {
			continue
		}
		p := x.Step(e.From)
		switch p.Status {
		case "waiting", "running", "pending", "review":
			return true, false
		case "failed", "timeout", "partial":
			if len(p.Selected) == 0 {
				return false, false
			}
		}
		selected = selected || slices.Contains(p.Selected, i)
	}
	return false, selected
}

// Advance performs bounded local computation synchronously. Only waits
// and provider calls need durable jobs. Siblings become ready together.
func (x *Execution) Advance(plan api.GraphPlan, now time.Time) ([]Dispatch, string) {
	var jobs []Dispatch
	joins := parallelArms(plan.Draft)
	status := "success"
	for i := range x.Steps {
		st := &x.Steps[i]
		for st.Status == "pending" {
			wait, selected := x.ready(plan, st.Node)
			if wait {
				break
			}
			if !selected {
				st.Status = "skipped"
				break
			}
			if !x.completedArms(joins[st.Node]) {
				st.Status, st.Reason = "failed", "invalid_input"
				break
			}
			st.Iteration++
			d, err := x.Dispatch(plan, st.Node)
			if err != nil || st.Iteration > max(1, d.Node.Repeat) || st.Iteration > 100 {
				st.Status = "failed"
				st.Reason = "invalid_input"
				break
			}
			st.Status = "running"
			if d.Node.Type == "engine.wait" {
				sec, _ := strconv.ParseFloat(d.Inputs[0].Value, 64)
				if sec <= 0 || sec > 86400 || sec != math.Trunc(sec) {
					st.Status = "failed"
					st.Reason = "invalid_wait"
					break
				}
				st.Status = "waiting"
				st.DueAt = now.Add(time.Duration(sec) * time.Second).UnixMilli()
				d.DueAt = st.DueAt
				jobs = append(jobs, d)
			} else if d.Step.Provider != "engine" || d.Node.Type == "engine.call" {
				jobs = append(jobs, d)
			} else if err := x.Accept(plan, d, calculate(d)); err != nil {
				st.Status = "failed"
				st.Reason = "invalid_result"
			}
		}
		switch st.Status {
		case "review":
			status = "review"
		case "running", "waiting", "pending":
			if status != "review" {
				status = "running"
			}
		case "failed", "timeout", "partial":
			if status == "success" || status == "partial" {
				if len(st.Selected) == 0 {
					status = "failed"
				} else {
					status = "partial"
				}
			}
		}
	}
	return jobs, status
}
