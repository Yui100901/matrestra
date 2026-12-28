package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type standaloneClient interface {
	PlanStandalone(context.Context, string, string, string) (engine.Process, error)
	Standalone(context.Context, engine.Process, string, string, bool) (string, error)
}

func standalone(kind string) bool {
	return kind == "rename" || kind == "remove_container"
}

func (o operation) standaloneTarget() string {
	if o.Kind == "rename" {
		return o.Name
	}
	return ""
}

func (o operation) independent() bool {
	p := o.Process
	return o.ProjectID == "" && o.Host.ProjectID == "" && strings.HasPrefix(o.Host.TargetID, serverPrefix) &&
		o.RunID == "" && o.Binding.Graph.ID == "" && o.Location == nil && o.Binding.ControlStamp != "" &&
		o.Binding.Permission == "containers.image" && !o.Host.DisabledImages && !o.Host.DisabledControl &&
		engine.StandaloneName(p.Name) && domain.ContainerID.MatchString(p.ID) && domain.Digest(p.Generation) &&
		domain.Digest(p.Image) && p.Image == o.Image && p.ID == o.ContainerID && p.Status == o.BeforeState &&
		(o.Kind == "rename" && (p.Status == "running" || p.Status == "created" || p.Status == "exited") &&
			engine.StandaloneName(o.Name) && o.Name != p.Name && o.OriginName == p.Name ||
			o.Kind == "remove_container" && o.Name == p.Name && p.Status == "exited")
}

func (o *operation) previewStandalone(ctx context.Context, c Engine, id, next string) error {
	agent, ok := c.(standaloneClient)
	if !ok || o.Binding.ControlStamp == "" {
		return access.ErrDenied
	}
	p, err := agent.PlanStandalone(ctx, id, o.Kind, next)
	if err != nil || p.ID != id {
		return access.ErrConflict
	}
	o.Process, o.ContainerID, o.Image, o.Name, o.BeforeState = p, id, p.Image, p.Name, p.Status
	if o.Kind == "rename" {
		o.OriginName, o.Name = p.Name, next
	}
	if !o.independent() {
		return access.ErrConflict
	}
	return nil
}

func (o *operation) runStandalone(ctx context.Context, c Engine, lookup bool) error {
	agent, ok := c.(standaloneClient)
	if !ok || !o.independent() {
		return access.ErrDenied
	}
	after, err := agent.Standalone(ctx, o.Process, o.Kind, o.standaloneTarget(), lookup)
	if err != nil {
		return err
	}
	if o.Kind == "remove_container" && after != "removed" || o.Kind == "rename" && after != o.BeforeState {
		return access.ErrConflict
	}
	o.AfterState = after
	return nil
}

// Only expose a positive answer. A hidden service, recovery or owner must
// not become discoverable by reading a server's inventory.
func (s *Service) offerStandalone(ctx context.Context, tx *sql.Tx, b binding, v engine.Inventory, out *api.ContainerInventory) {
	if b.Host.ProjectID != "" || !strings.HasPrefix(b.Host.TargetID, serverPrefix) || b.Host.DisabledControl || b.Host.DisabledImages {
		return
	}
	scope := serverScope(b.Machine.Binding.NodeID)
	if s.Background(ctx, tx, b.Actor, "containers.image", scope) != nil || s.Background(ctx, tx, b.Actor, "containers.control", scope) != nil {
		return
	}
	blocked, err := s.containerReservations(ctx, tx, b, "")
	if err != nil {
		return
	}
	for i, item := range v.Containers {
		out.Containers[i].Standalone = item.Standalone && !blocked[item.ID] && !blocked[item.Name]
	}
}

// Called on the result of preview, confirmation, job admission and each
// mutation guard. An occupied destination name is as unsafe as a bound ID.
func (s *Service) checkStandalone(ctx context.Context, tx *sql.Tx, o operation) error {
	if !standalone(o.Kind) {
		return nil
	}
	if !o.independent() {
		return access.ErrDenied
	}
	blocked, err := s.containerReservations(ctx, tx, o.Binding, o.ID)
	if err != nil || blocked[o.ContainerID] || blocked[o.Process.Name] || blocked[o.Name] {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) containerReservations(ctx context.Context, tx *sql.Tx, b binding, own string) (map[string]bool, error) {
	server, ok := strings.CutPrefix(b.Host.TargetID, serverPrefix)
	if !ok || server == "" || server != b.Machine.Binding.NodeID || b.Host.Engine == "" || s.ContainerSelectors == nil {
		return nil, access.ErrDenied
	}
	var busy bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM containers_locks
 WHERE engine=? AND NOT(space_id=? AND operation=?))`, b.Host.Engine, b.Actor.Space, own).Scan(&busy)
	if err != nil || busy {
		return nil, access.ErrConflict
	}
	selectors, err := s.ContainerSelectors(ctx, tx, b.Actor.Space, server)
	if err != nil {
		return nil, err
	}
	blocked := map[string]bool{}
	for _, selector := range selectors {
		if !engine.ValidLogSelector(selector) {
			return nil, access.ErrConflict
		}
		blocked[strings.TrimPrefix(selector, "name:")] = true
	}
	if err := stackReservations(ctx, tx, b, blocked); err != nil {
		return nil, err
	}
	// Query all matching records on this engine, not a user's visible page.
	rows, err := tx.QueryContext(ctx, `SELECT id,state,snapshot FROM containers_operations
 WHERE space_id=? AND json_extract(CAST(snapshot AS TEXT),'$.host.engine')=? AND id!=?
 AND (state IN ('queued','running','inspecting','review') OR
 (state='success' AND json_extract(CAST(snapshot AS TEXT),'$.kind') IN ('create','restore','deploy','capture','recreate','recover')))`,
		b.Actor.Space, b.Host.Engine, own)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		var raw []byte
		var o operation
		if err := rows.Scan(&id, &state, &raw); err != nil {
			return nil, err
		}
		if state != "success" || json.Unmarshal(raw, &o) != nil || o.ID != id || o.State != state ||
			o.Binding.Actor.Space != b.Actor.Space || o.Host.Engine != b.Host.Engine || o.Host != o.Binding.Host ||
			!domain.ContainerID.MatchString(o.ContainerID) {
			return nil, access.ErrConflict
		}
		blocked[o.ContainerID] = true
		if o.Kind == "deploy" || o.RunID != "" {
			blocked[o.Name] = true
		}
		if recreation(o.Kind) {
			if o.Swap == nil || !domain.ContainerID.MatchString(o.Swap.Original) || !domain.ContainerID.MatchString(o.Swap.Candidate) {
				return nil, access.ErrConflict
			}
			blocked[o.Swap.Original], blocked[o.Swap.Candidate] = true, true
		}
	}
	return blocked, rows.Err()
}

func stackReservations(ctx context.Context, tx *sql.Tx, b binding, blocked map[string]bool) error {
	rows, err := tx.QueryContext(ctx, "SELECT operation_id,instances FROM containers_stacks WHERE space_id=? AND engine=?", b.Actor.Space, b.Host.Engine)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		var items []engine.ComposeInstance
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		if id == "" || json.Unmarshal(raw, &items) != nil || len(items) == 0 {
			return access.ErrConflict
		}
		for _, item := range items {
			if item.Operation != id || !domain.ContainerID.MatchString(item.ID) || !domain.Name.MatchString(item.Name) {
				return access.ErrConflict
			}
			blocked[item.ID], blocked[item.Name] = true, true
		}
	}
	return rows.Err()
}
