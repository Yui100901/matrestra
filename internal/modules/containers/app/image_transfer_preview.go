package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type transferTagger interface {
	TransferTag(context.Context, string, domain.Pin) (string, error)
	MoveTransferTag(context.Context, string, string, domain.Pin) error
}

func (s *Service) ImageTransferPreview(ctx context.Context, in api.ImageTransferPlan) (api.ContainerOperation, error) {
	return s.previewTransfer(ctx, in, api.ContainerRef{})
}

func (s *Service) ImageTransferRetry(ctx context.Context, ref api.ContainerRef) (api.ContainerOperation, error) {
	if ref.ProjectID == "" || !object.MatchString(ref.ID) || ref.Revision <= 0 {
		return api.ContainerOperation{}, access.ErrInvalid
	}
	return s.previewTransfer(ctx, api.ImageTransferPlan{}, ref)
}

// The caller cannot substitute a credential, host or digest while retrying.
// All selected objects are reauthorized in the current login session.
func (s *Service) previewTransfer(ctx context.Context, in api.ImageTransferPlan, ref api.ContainerRef) (api.ContainerOperation, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var out api.ContainerOperation
	var o, prior operation
	var pair transferEndpoints
	err := s.Run(ctx, "containers.distribution_plan", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if ref.ID != "" {
			v, err := load(ctx, tx, a.Space, ref.ID)
			if err != nil || v.ContainerRef != ref || v.Applicant != a.Member || v.TransferPlan == nil || v.Transfer == nil ||
				!v.retryable(s.Bus.Now().UnixMilli()) {
				return access.ErrDenied
			}
			prior, in = v, *v.TransferPlan
		}
		batch, id, err := transferID(a, in, ref.ID)
		if err != nil {
			return err
		}
		pair, err = s.transferBindings(ctx, tx, a, in)
		if err != nil {
			return err
		}
		v, exists, err := transferExisting(ctx, tx, a, id, in, ref.ID)
		if err != nil {
			return err
		}
		if exists {
			out = s.display(ctx, tx, a, v)
			return nil
		}
		kind := distribute
		if in.ToRegistry {
			kind = mirror
		}
		o = newOperation(pair.to, id, kind, s.Bus.Now())
		o.TransferSource = &pair.from
		o.TransferPlan = &in
		o.Transfer = &api.ImageTransferReceipt{Source: in.Source, SourceRepository: repository(pair.source),
			TargetRepository: repository(pair.source), TargetTag: in.TargetTag, Replace: in.Replace, Attempt: 1, RetryOf: ref.ID}
		if in.ToRegistry {
			o.Transfer.TargetRepository = repository(pair.destination)
		}
		if prior.Transfer != nil {
			if prior.BatchID != batch || prior.Transfer.SourceRepository != o.Transfer.SourceRepository ||
				prior.Transfer.TargetRepository != o.Transfer.TargetRepository {
				return access.ErrConflict
			}
			o.Transfer.Attempt = prior.Transfer.Attempt + 1
			o.Image, o.Manifest, o.Transfer.Platform = prior.Image, prior.Manifest, prior.Transfer.Platform
		}
		o.BatchID, o.RegistryTag = batch, in.Tag
		o.Name = o.transferTag()
		if _, err := o.batchPin(ctx, tx); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "containers.distribution_plan", id)
	})
	if err != nil {
		return api.ContainerOperation{}, err
	}
	if out.ID != "" {
		return out, nil
	}
	guard := func(ctx context.Context, tx *sql.Tx) error {
		_, _, err := s.checkTransfer(ctx, tx, o)
		return err
	}
	// Record an authorized, blocked item as a receipt. No credential, URL
	// query, endpoint error or response body is reflected in the outcome.
	failure := s.observeTransfer(ctx, &o, pair, guard)
	err = s.Run(ctx, "containers.distribution_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != o.Binding.Actor {
			return access.ErrDenied
		}
		if err := o.transferProtection(ctx, tx, true); err != nil {
			return err
		}
		if err := guard(ctx, tx); err != nil {
			return err
		}
		existing, exists, err := transferExisting(ctx, tx, a, o.ID, in, ref.ID)
		if err != nil {
			return err
		}
		if exists {
			out = s.display(ctx, tx, a, existing)
			return nil
		}
		// Two destinations may have been previewed concurrently. The first
		// committed manifest wins even if the tag moved between requests.
		changed, err := o.batchPin(ctx, tx)
		if err != nil {
			return err
		}
		if changed {
			failure = "transfer_source_changed"
		}
		if failure != "" {
			o.State, o.Outcome, o.FinishedAt = "failed", failure, s.Bus.Now().UnixMilli()
		}
		if err := s.save(ctx, tx, a, &o); err != nil {
			return err
		}
		out = s.display(ctx, tx, a, o)
		return nil
	})
	if err != nil {
		return api.ContainerOperation{}, err
	}
	return out, nil
}

func (o *operation) batchPin(ctx context.Context, tx *sql.Tx) (bool, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM containers_operations WHERE space_id=? AND project_id=? AND applicant=?
 AND json_extract(CAST(snapshot AS TEXT),'$.batchId')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.transfer.sourceRepository')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.registryTag')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.manifest')!='' LIMIT 1`,
		o.Binding.Actor.Space, o.ProjectID, o.Applicant, o.BatchID, o.Transfer.SourceRepository, o.RegistryTag).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	p, err := load(ctx, tx, o.Binding.Actor.Space, id)
	if err != nil || p.Transfer == nil || !domain.Digest(p.Manifest) || !domain.Digest(p.Image) || !domain.Platform(p.Transfer.Platform) {
		return false, access.ErrConflict
	}
	changed := o.Manifest != "" && o.transferPin() != p.transferPin()
	o.Image, o.Manifest, o.Transfer.Platform = p.Image, p.Manifest, p.Transfer.Platform
	return changed, nil
}

func (s *Service) observeTransfer(ctx context.Context, o *operation, pair transferEndpoints, guard Guard) string {
	var pin domain.Pin
	err := s.private(ctx, pair.from, pair.source, guard, func(c *registry.Client, password []byte) error {
		digest, err := c.Resolve(ctx, password, o.RegistryTag)
		if err != nil {
			return err
		}
		if o.Manifest != "" && o.Manifest != digest {
			return errTransferDrift
		}
		pin, err = c.Describe(ctx, password, digest)
		return err
	})
	if errors.Is(err, errTransferDrift) {
		return "transfer_source_changed"
	}
	if err != nil {
		return "transfer_source_unavailable"
	}
	o.Image, o.Manifest, o.Transfer.Platform = pin.ID, pin.Manifest, pin.Platform
	if o.Kind == distribute && o.Host.Platform != pin.Platform {
		return "transfer_platform"
	}
	live, err := s.observeDestination(ctx, *o, pair.destination, guard)
	if err != nil {
		return "transfer_target_unavailable"
	}
	o.Transfer.Previous = live
	if live != "" && !o.matchesTransfer(live) && !o.Transfer.Replace {
		return "transfer_occupied"
	}
	return ""
}

func (s *Service) observeDestination(ctx context.Context, o operation, p Policy, guard Guard) (string, error) {
	var result string
	var err error
	b := o.Binding
	if o.Kind == mirror {
		err = s.private(ctx, b, p, guard, func(c *registry.Client, password []byte) error {
			var e error
			result, e = c.ResolveOptional(ctx, password, o.Transfer.TargetTag)
			return e
		})
	} else {
		err = s.Connect(ctx, b.Actor, b.Machine, p, guard, func(c Engine) error {
			manager, ok := c.(transferTagger)
			if !ok {
				return access.ErrDenied
			}
			var e error
			result, e = manager.TransferTag(ctx, o.transferTag(), o.transferPin())
			return e
		})
	}
	if err != nil || result != "" && !domain.Digest(result) {
		return "", access.ErrConflict
	}
	return result, nil
}
