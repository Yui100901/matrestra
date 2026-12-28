package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Segment only after the entire frozen group has been checked and physical
// hosts deduplicated. The stamp detects drift, never grants authority. An
// alias or changed SSH identity outside the selected range matters too.
func groupSegments(group string, in api.OpsGroupRequest, out api.OpsExpansion, hosts map[string]string) ([]api.OpsGroupSegment, error) {
	raw, err := json.Marshal([]any{group, in.SnapshotID, in.Kind, out.Revision, out.Targets, out.Excluded, hosts})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	n := len(out.Targets)
	parts := make([]api.OpsGroupSegment, (n+domain.MaxHosts-1)/domain.MaxHosts)
	for i := range parts {
		parts[i] = api.OpsGroupSegment{
			GroupID: group, RoundID: in.RoundID, Stamp: hex.EncodeToString(sum[:]),
			Index: i + 1, Count: len(parts), Eligible: n, Size: min(domain.MaxHosts, n-i*domain.MaxHosts),
		}
	}
	return parts, nil
}

func matchesSegment(out api.OpsExpansion, d api.OpsDefinition) bool {
	targets := out.Targets
	if segment := d.Segment; segment != nil {
		if segment.Index < 1 || segment.Index > len(out.Segments) || out.Segments[segment.Index-1] != *segment {
			return false
		}
		start := (segment.Index - 1) * domain.MaxHosts
		targets = targets[start : start+segment.Size]
	} else if out.TooMany {
		return false
	}
	if len(targets) != len(d.Nodes) {
		return false
	}
	for _, t := range targets {
		if !slices.Contains(d.Nodes, t.Node) {
			return false
		}
	}
	return true
}

// Record the receipt atomically with the run, job and audit. Re-running the
// same snapshot deliberately starts a new round with its own first run.
func recordSegment(ctx context.Context, tx *sql.Tx, a access.Subject, part api.OpsGroupSegment, runID string) error {
	round := part.RoundID
	if round == "" {
		round = runID
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO ops_group_runs(space_id,member,round_id,segment,run_id)
 VALUES(?,?,?,?,?) ON CONFLICT(space_id,member,round_id,segment) DO NOTHING`, a.Space, a.Member, round, part.Index, runID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return access.ErrConflict
	}
	return err
}

// A command ID can have different definitions on different machines.
// Compare the effective arguments as well as the operator's public inputs.
func sameGroupOperation(prior, next snapshot) bool {
	a, b := prior.Change.Definition, next.Change.Definition
	if prior.Config != next.Config || a.Kind != b.Kind || a.Command != b.Command || a.Preset != b.Preset ||
		a.Path != b.Path || a.Baseline != b.Baseline || a.Content != b.Content || a.Validation != b.Validation {
		return false
	}
	if a.Kind == "command" {
		args := prior.Policies[a.Nodes[0]].Args
		for _, node := range b.Nodes {
			if !slices.Equal(args, next.Policies[node].Args) {
				return false
			}
		}
	}
	return true
}

// Current expansion has already checked the snapshot, approval and each
// server's read and action grants. Never show partial progress against a
// different roster. A new dispatch must keep the first operation's inputs.
func segmentRuns(ctx context.Context, tx *sql.Tx, a access.Subject, out api.OpsExpansion, round string, next *snapshot) ([]api.OpsGroupSubmission, error) {
	if !out.TooMany {
		return nil, access.ErrConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT g.segment,r.snapshot FROM ops_group_runs g
 JOIN ops_runs r ON r.space_id=g.space_id AND r.member=g.member AND r.id=g.run_id
 WHERE g.space_id=? AND g.member=? AND g.round_id=? ORDER BY g.segment`, a.Space, a.Member, round)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var submitted []api.OpsGroupSubmission
	found := false
	for rows.Next() {
		var raw []byte
		var index int
		if err := rows.Scan(&index, &raw); err != nil {
			return nil, err
		}
		var r struct {
			Frozen  snapshot
			Summary api.OpsSummary
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		d := r.Frozen.Change.Definition
		if r.Frozen.Actor != a || r.Summary.Member != a.Member || d.Segment == nil || d.Segment.Index != index {
			return nil, access.ErrDenied
		}
		if r.Summary.ID == round && d.Segment.RoundID == "" {
			found = true
			d.Segment.RoundID = round
		}
		if !matchesSegment(out, d) || next != nil && (next.Change.Definition.Segment.Index == index || !sameGroupOperation(r.Frozen, *next)) {
			return nil, access.ErrConflict
		}
		submitted = append(submitted, api.OpsGroupSubmission{Index: index, Run: r.Summary})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, access.ErrDenied
	}
	return submitted, nil
}
