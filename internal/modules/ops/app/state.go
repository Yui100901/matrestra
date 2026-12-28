package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Yui100901/matrestra/api"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Guard func(context.Context, *sql.Tx) error
type Call struct {
	Progress                         func(stdout, stderr string) bool
	RunID, RestoreDigest, ReloadPath string
	Actor                            access.Subject
	Target                           contract.Target
	Definition                       api.OpsDefinition
	Before                           string
	Check                            bool
	Policy                           InvocationPolicy
}
type Service struct {
	access.Runtime
	Commands       []string
	Catalog        []api.OpsCommand
	Lifecycle      bool
	ConfigVersion  string
	BaseRoot       string
	Servers        func(context.Context, *sql.Tx, string, access.Filter) ([]api.Server, error)
	RequireTargets func(context.Context, *sql.Tx, access.Subject, string) (api.FrozenGroup, error)
	CheckFrozen    func(context.Context, *sql.Tx, access.Subject, string) error
	Candidate      func(context.Context, *sql.Tx, access.Subject, string) (contract.Target, string, error)
	Freeze         func(context.Context, *sql.Tx, access.Subject, string) (contract.Target, error)
	Trusted        func(context.Context, *sql.Tx, access.Subject, string) (api.SSHBinding, error)
	Resolve        func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Impact         func(context.Context, *sql.Tx, access.Subject, string) ([]string, error)
	Protect        func(context.Context, *sql.Tx, contract.Target, string) error
	Invoke         func(context.Context, Call, Guard) (api.OpsResult, error)
}
type snapshot struct {
	Actor    access.Subject
	Change   api.OpsChange
	Targets  []api.OpsTarget
	Hosts    []contract.Target
	Config   string
	Policies map[string]InvocationPolicy `json:",omitempty"`
}
type confirmation struct {
	ID, Stamp    string
	Expires      int64
	Frozen       snapshot
	Previous     *api.OpsSchedule     `json:",omitempty"`
	Replacement  *api.OpsPlan         `json:",omitempty"`
	Bindings     []api.SSHBinding     `json:",omitempty"`
	Affected     []api.OpsAffectedRun `json:",omitempty"`
	PlanRevision int64                `json:",omitempty"`
	Selected     []string             `json:",omitempty"`
	Excluded     []api.OpsCandidate   `json:",omitempty"`
}
type run struct {
	Terminal             *terminalState `json:",omitempty"`
	Frozen               snapshot
	Summary              api.OpsSummary
	Results              []api.OpsResult
	Job, Cause           string
	Request              string `json:",omitempty"`
	Active               []int
	Failures, AfterBatch int
	Retry, Prepared      bool
}

func read[T any](row interface{ Scan(...any) error }) (T, error) {
	var item T
	var raw []byte
	err := row.Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return item, access.ErrDenied
	}
	if err != nil {
		return item, err
	}
	err = json.Unmarshal(raw, &item)
	return item, err
}
func load(ctx context.Context, tx *sql.Tx, space, id string) (run, error) {
	return read[run](tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_runs WHERE space_id=? AND id=?", space, id))
}
func (s *Service) save(ctx context.Context, tx *sql.Tx, r *run) error {
	v := &r.Summary
	domain.Count(v, r.Results)
	v.UpdatedAt = s.Bus.Now().UnixMilli()
	v.Revision++
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	// A lost response may be followed by a fresh preflight of the same
	// request. Roll back the enqueue in that transaction on first-write conflict.
	result, err := tx.ExecContext(ctx, `INSERT INTO ops_runs(space_id,id,member,plan_id,due,status,started_at,snapshot,host_node,request_key) VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET status=excluded.status,snapshot=excluded.snapshot WHERE ? > 1`,
		r.Frozen.Actor.Space, v.ID, v.Member, v.PlanID, v.Due, v.Status, v.StartedAt, raw, v.HostNode, r.Request, v.Revision)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return access.ErrConflict
	}
	return nil
}
func (s *Service) event(ctx context.Context, tx *sql.Tx, r *run, v api.OpsResult) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO ops_events(space_id,run_id,node_id,at,result) VALUES(?,?,?,?,?)", r.Frozen.Actor.Space, r.Summary.ID, v.Node, s.Bus.Now().UnixMilli(), raw)
	return err
}
func scope(id string) api.Scope { return nodes.Scope(api.Node{Kind: "server", ID: id}) }
func visible(allow access.Filter, d api.OpsDefinition) bool {
	for _, id := range d.Nodes {
		if !allow(scope(id)) {
			return false
		}
	}
	return true
}
func (s *Service) List(ctx context.Context) (api.OpsPage, error) {
	out := api.OpsPage{Plans: []api.OpsPlan{}, Runs: []api.OpsSummary{}, Ticks: []api.OpsTick{}, Commands: s.Commands, Lifecycle: s.Lifecycle}
	err := s.LocalRead(ctx, "ops.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "ops.read")
		if err != nil {
			return err
		}
		out.SavedTargets, err = s.savedTargets(ctx, tx, a, allow)
		if err != nil {
			return err
		}
		if !out.Lifecycle {
			out.Lifecycle, err = s.hasLifecycle(ctx, tx, a, allow)
			if err != nil {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, "SELECT snapshot,next_at FROM ops_plans WHERE space_id=? AND member=? ORDER BY id", a.Space, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		plans := map[string]bool{}
		for rows.Next() {
			var raw []byte
			var f snapshot
			var at int64
			if err := rows.Scan(&raw, &at); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &f); err != nil {
				return err
			}
			if visible(allow, f.Change.Definition) {
				out.Plans = append(out.Plans, api.OpsPlan{Definition: f.Change.Definition, Member: a.Member, NextAt: at})
				plans[f.Change.Definition.ID] = true
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		const limit = 100
		rows, err = tx.QueryContext(ctx, "SELECT snapshot FROM ops_runs WHERE space_id=? AND member=? ORDER BY started_at DESC,id LIMIT ?", a.Space, a.Member, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		count := 0
		var oldest api.OpsSummary
		for rows.Next() {
			var raw []byte
			var r run
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &r); err != nil {
				return err
			}
			count++
			oldest = r.Summary
			if visible(allow, r.Frozen.Change.Definition) {
				out.Runs = append(out.Runs, r.Summary)
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if count == limit {
			if err = earlierRuns(ctx, tx, a, allow, &out, oldest); err != nil {
				return err
			}
			if err = earlierPauses(ctx, tx, a, allow, out.Plans, oldest); err != nil {
				return err
			}
		}
		const recentTicks = tickSelect + `
 WHERE t.space_id=? AND t.member=? ORDER BY t.at DESC,t.due DESC,t.plan_id LIMIT 100`
		rows, err = tx.QueryContext(ctx, recentTicks, a.Space, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, ok, err := readTick(rows, a, allow)
			if err != nil {
				return err
			}
			if !ok || !plans[v.PlanID] {
				continue
			}
			out.Ticks = append(out.Ticks, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.OpsPage{}, err
	}
	return out, nil
}
func (s *Service) Detail(ctx context.Context, in api.OpsRef) (api.OpsDetail, error) {
	out := api.OpsDetail{History: []api.OpsResult{}}
	err := s.LocalRead(ctx, "ops.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := load(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		allow, err := s.ScopeFilter(ctx, tx, "ops.read")
		if err != nil {
			return err
		}
		if r.Summary.Member != a.Member || !visible(allow, r.Frozen.Change.Definition) {
			return access.ErrDenied
		}
		out.Summary, out.Definition, out.Results, out.Targets = r.Summary, r.Frozen.Change.Definition, r.Results, r.Frozen.Targets
		if r.Terminal != nil || r.Summary.Session != "" || r.Frozen.Change.Session != "" {
			if _, _, err := s.sessionAccess(ctx, tx, a, in.ID, r); err != nil {
				// Preserve execution status and reconciliation evidence.
				out.OutputHidden = true
				for i := range out.Results {
					out.Results[i].Output, out.Results[i].Stderr = "", ""
				}
			}
		}
		if node := r.Summary.HostNode; node != "" {
			if err := s.readHost(ctx, tx, a, node); err != nil {
				return err
			}
			if len(r.Frozen.Hosts) != 1 || r.Frozen.Hosts[0].Binding.NodeID != node {
				return access.ErrConflict
			}
			b := r.Frozen.Hosts[0].Binding
			out.Host = &api.OpsHostIdentity{User: b.User, Address: b.Address, Fingerprint: b.Trusted.Fingerprint, Cause: r.Cause}
		}
		if r.Summary.Stopped > 0 || out.Definition.Kind == "write" {
			// Preserve the original receipts in history, but even older
			// clients must not offer to retry a closed run or replay stale file versions.
			for i := range out.Results {
				out.Results[i].Retryable = false
			}
		}
		if out.Definition.Kind == "read" {
			canRead, err := s.ScopeFilter(ctx, tx, "ops.file_read")
			if err != nil || !visible(canRead, out.Definition) {
				return access.ErrDenied
			}
		}
		out.FileSource = s.visibleFileSource(ctx, tx, a, allow, r.Frozen.Change.FileSource)
		if (out.Definition.Kind == "write" || out.Definition.Kind == "read") && r.Summary.Status != "running" {
			out.FileActions = s.fileActions(ctx, tx, a, r)
		}
		rows, err := tx.QueryContext(ctx, "SELECT result FROM ops_events WHERE space_id=? AND run_id=? ORDER BY seq DESC LIMIT 200", a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var v api.OpsResult
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if out.OutputHidden {
				v.Output, v.Stderr = "", ""
			}
			out.History = append(out.History, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.OpsDetail{}, err
	}
	return out, nil
}

func LogResource(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) (access.ObjectCheck, error) {
	var found int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM ops_events WHERE space_id=? AND node_id=? LIMIT 1", space, v.Target).Scan(&found)
	return access.ObjectCheck{Point: "ops.read", Target: scope(v.Target)}, err
}
func Output(ctx context.Context, tx *sql.Tx, space, id string, cur logs.Cursor) (logs.Batch, error) {
	b := logs.Batch{Next: cur}
	rows, err := tx.QueryContext(ctx, "SELECT seq,at,run_id,result FROM ops_events WHERE space_id=? AND node_id=? AND seq>? ORDER BY seq LIMIT 129", space, id, cur.Offset)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(b.Lines) == 128 {
			b.More = true
			break
		}
		var v logs.Entry
		var raw []byte
		var result api.OpsResult
		var runID string
		if err := rows.Scan(&b.Next.Offset, &v.At, &runID, &raw); err != nil {
			return b, err
		}
		if err = json.Unmarshal(raw, &result); err != nil {
			return b, err
		}
		v.Text = fmt.Sprintf("%s batch=%d attempt=%d %s exit=%d", runID, result.Batch, result.Attempt, result.Status, result.Exit)
		b.Lines = append(b.Lines, v)
	}
	return b, rows.Err()
}
