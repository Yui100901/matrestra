package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	mirror     = "registry_copy"
	distribute = "image_distribution"
)

func (o operation) transferKind() bool { return o.Kind == mirror || o.Kind == distribute }

func (o operation) lockKey() string {
	if o.Kind == mirror && o.Transfer != nil {
		// Unlike an engine operation, an isolated registry write can run
		// without a machine. Serialize the same remote tag across aliases.
		return "registry/" + domain.Sum([]byte(o.transferTag()))
	}
	return o.Host.Engine
}

func (o operation) transferTag() string {
	return o.Transfer.TargetRepository + ":" + o.Transfer.TargetTag
}
func (o operation) transferPin() domain.Pin {
	return domain.Pin{ID: o.Image, Manifest: o.Manifest, Platform: o.Transfer.Platform}
}
func (o operation) matchesTransfer(id string) bool {
	return id != "" && (id == o.Manifest || o.Kind == distribute && id == o.Image)
}
func repository(p Policy) string {
	if p.Registry == nil {
		return ""
	}
	return p.Registry.Host + "/" + p.Registry.Repository
}

func (s *Service) transferEnd(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget, policy int64, fromRegistry bool) (binding, Policy, error) {
	var b binding
	var p Policy
	var err error
	if ref.TargetID == "" && fromRegistry {
		b, p, err = s.projectRegistry(ctx, tx, a, ref, true)
	} else {
		b, p, err = s.bind(ctx, tx, a, ref, "containers.image", api.GraphRef{}, fromRegistry)
	}
	if err != nil {
		return b, p, err
	}
	if ref.TargetID != "" && b.Host.Stage != "test" || fromRegistry && p.Registry == nil {
		return b, p, access.ErrDenied
	}
	if b.Host.PolicyRevision != policy {
		return b, p, access.ErrConflict
	}
	return b, p, nil
}

type transferEndpoints struct {
	from, to            binding
	source, destination Policy
}

func (s *Service) transferBindings(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ImageTransferPlan) (transferEndpoints, error) {
	var ends transferEndpoints
	if in.Source.ProjectID == "" || in.Source.ProjectID != in.Target.ProjectID || !registry.ValidTag(in.Tag) ||
		!registry.ValidTag(in.TargetTag) || in.RequestID == "" || !in.ToRegistry && in.Target.TargetID == "" {
		return ends, access.ErrInvalid
	}
	var err error
	ends.from, ends.source, err = s.transferEnd(ctx, tx, a, in.Source, in.SourcePolicy, true)
	if err != nil {
		return ends, err
	}
	ends.to, ends.destination, err = s.transferEnd(ctx, tx, a, in.Target, in.TargetPolicy, in.ToRegistry)
	if err != nil {
		return ends, err
	}
	if in.ToRegistry {
		if ends.to.Registry.ReferenceID == "" || ends.destination.Registry.Version <= 0 {
			return ends, access.ErrDenied
		}
		if repository(ends.source) == repository(ends.destination) && in.Tag == in.TargetTag {
			return ends, access.ErrInvalid
		}
	} else if !engine.ValidImageTag(repository(ends.source) + ":" + in.TargetTag) {
		return ends, access.ErrInvalid
	}
	return ends, nil
}

// Bind both sides even for read-only observations. A vault grant for the
// source can neither authorize nor be forwarded to the destination.
func (s *Service) checkTransfer(ctx context.Context, tx *sql.Tx, o operation) (Policy, Policy, error) {
	if o.TransferSource == nil || o.TransferPlan == nil || o.Transfer == nil || !o.transferKind() {
		return Policy{}, Policy{}, access.ErrConflict
	}
	in, r := *o.TransferPlan, o.Transfer
	ends, err := s.transferBindings(ctx, tx, o.Binding.Actor, in)
	if err != nil {
		return Policy{}, Policy{}, err
	}
	dest := repository(ends.source)
	if in.ToRegistry {
		dest = repository(ends.destination)
	}
	if ends.from != *o.TransferSource || ends.to != o.Binding || o.Host != ends.to.Host || o.ProjectID != in.Target.ProjectID ||
		in.ToRegistry != (o.Kind == mirror) || r.Source != in.Source || o.RegistryTag != in.Tag || r.TargetTag != in.TargetTag || r.Replace != in.Replace ||
		r.SourceRepository != repository(ends.source) || r.TargetRepository != dest {
		return Policy{}, Policy{}, access.ErrConflict
	}
	if o.Kind == distribute && r.Previous != "" && !o.matchesTransfer(r.Previous) {
		if err = o.transferProtection(ctx, tx, false); err != nil {
			return Policy{}, Policy{}, err
		}
	}
	return ends.source, ends.destination, nil
}

// A registry tag and a local Docker tag are different resources. A local
// replacement must respect engine retention, including a protect/unprotect
// change between preview and dispatch.
func (o *operation) transferProtection(ctx context.Context, tx *sql.Tx, preview bool) error {
	if o.Kind != distribute || o.Transfer.Previous == "" || o.matchesTransfer(o.Transfer.Previous) {
		return nil
	}
	previous := *o
	previous.Kind, previous.Image = "remove", o.Transfer.Previous
	if err := protection(ctx, tx, &previous, preview); err != nil {
		return err
	}
	o.RetentionRevision = previous.RetentionRevision
	return nil
}

func transferID(a access.Subject, in api.ImageTransferPlan, retry string) (string, string, error) {
	if in.RequestID == "" {
		return "", "", access.ErrInvalid
	}
	batch, err := access.CreationID(a, "containers.distribution."+in.Source.ProjectID, in.RequestID)
	if err != nil {
		return "", "", err
	}
	key, _ := json.Marshal([]any{in.Source.ProjectID, in.Source.TargetID, in.Target.TargetID, in.ToRegistry, in.Tag, in.TargetTag, retry})
	id, err := access.CreationID(a, "containers.transfer."+domain.Sum(key), in.RequestID)
	return batch, id, err
}

// Each receipt is queried through the current project grants. Private
// binding snapshots, request IDs and vault references never leave the app.
func (s *Service) ImageTransferHistory(ctx context.Context, in api.ContainerQuery) (api.ImageTransferHistory, error) {
	out := api.ImageTransferHistory{Items: []api.ContainerOperation{}}
	if in.ProjectID == "" || in.Offset < 0 || in.ID != "" && (in.Offset != 0 || !object.MatchString(in.ID)) {
		return out, access.ErrInvalid
	}
	err := s.Run(ctx, "containers.distribution_history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.read(ctx, tx, a, in.ProjectID); err != nil {
			return err
		}
		if err := s.Demand(ctx, tx, "containers.image", projects.Scope(in.ProjectID)); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM containers_operations WHERE space_id=? AND project_id=? AND applicant=?
 AND json_type(CAST(snapshot AS TEXT),'$.transfer')='object' AND (?='' OR id=?) ORDER BY created_at DESC,id DESC LIMIT 51 OFFSET ?`,
			a.Space, in.ProjectID, a.Member, in.ID, in.ID, in.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ids) > 50 {
			out.More = true
			ids = ids[:50]
		}
		for _, id := range ids {
			o, err := load(ctx, tx, a.Space, id)
			if err != nil || o.Applicant != a.Member || o.ProjectID != in.ProjectID || !o.transferKind() || o.Transfer == nil {
				return access.ErrConflict
			}
			v := s.display(ctx, tx, a, o)
			if o.retryable(s.Bus.Now().UnixMilli()) {
				v.Actions = append(v.Actions, "retry")
			}
			out.Items = append(out.Items, v)
		}
		return nil
	})
	if err != nil {
		return api.ImageTransferHistory{}, err
	}
	return out, nil
}

func (o operation) retryable(now int64) bool {
	return o.transferKind() && (o.State == "failed" || o.State == "abandoned" || o.State == "preview" && o.ExpiresAt <= now)
}

func transferExisting(ctx context.Context, tx *sql.Tx, a access.Subject, id string, in api.ImageTransferPlan, previous string) (operation, bool, error) {
	var exists bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM containers_operations WHERE space_id=? AND id=?)", a.Space, id).Scan(&exists)
	if err != nil || !exists {
		return operation{}, false, err
	}
	o, err := load(ctx, tx, a.Space, id)
	if err != nil || o.TransferPlan == nil || *o.TransferPlan != in || o.Transfer == nil || o.Transfer.RetryOf != previous || o.Applicant != a.Member {
		return operation{}, false, access.ErrConflict
	}
	return o, true, nil
}

var errTransferDrift = errors.New("image transfer changed")
