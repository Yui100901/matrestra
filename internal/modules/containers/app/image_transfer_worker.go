package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// All downloads precede the remote write. A lost write receipt requires
// manual reconciliation. Neither queue retries nor an ordinary transfer
// retry may silently replay an indeterminate effect.
func (s *Service) runTransfer(ctx context.Context, o *operation, guard Guard) (string, string) {
	var source, dest Policy
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := guard(ctx, tx); err != nil {
			return err
		}
		var err error
		source, dest, err = s.checkTransfer(ctx, tx, *o)
		return err
	})
	if err != nil {
		return "failed", "stale_or_denied"
	}
	pin := o.transferPin()
	if !domain.Digest(pin.ID) || !domain.Digest(pin.Manifest) || !domain.Platform(pin.Platform) ||
		o.Kind == distribute && o.Host.Platform != pin.Platform {
		return "failed", "transfer_platform"
	}
	current, err := s.observeDestination(ctx, *o, dest, guard)
	if err != nil {
		return "failed", "transfer_target_unavailable"
	}
	exists := o.matchesTransfer(current)
	if !exists && (current != o.Transfer.Previous || current != "" && !o.Transfer.Replace) {
		return "failed", "transfer_target_changed"
	}
	var img domain.Image
	defer func() { img.Close() }()
	err = s.private(ctx, *o.TransferSource, source, guard, func(c *registry.Client, password []byte) error {
		digest, err := c.Resolve(ctx, password, o.RegistryTag)
		if err != nil {
			return err
		}
		if digest != pin.Manifest {
			return errTransferDrift
		}
		if exists {
			return nil
		}
		img, err = c.Pull(ctx, password, pin.Manifest, pin.Platform)
		if err != nil {
			return err
		}
		if img.Pin(pin.Platform) != pin {
			return errTransferDrift
		}
		digest, err = c.Resolve(ctx, password, o.RegistryTag)
		if err != nil {
			return err
		}
		if digest != pin.Manifest {
			return errTransferDrift
		}
		return nil
	})
	if errors.Is(err, errTransferDrift) {
		return "failed", "transfer_source_changed"
	}
	if err != nil {
		return "failed", "transfer_source_unavailable"
	}
	if exists {
		return "success", "transfer_present"
	}
	attempted := false
	b := o.Binding
	if o.Kind == mirror {
		err = s.private(ctx, b, dest, guard, func(c *registry.Client, password []byte) error {
			live, err := c.ResolveOptional(ctx, password, o.Transfer.TargetTag)
			if err != nil {
				return err
			}
			if live != current {
				return errTransferDrift
			}
			attempted = true
			return c.PushChecked(ctx, password, o.Transfer.TargetTag, img, pin, current)
		})
	} else {
		err = s.Connect(ctx, b.Actor, b.Machine, dest, guard, func(c Engine) error {
			manager, ok := c.(transferTagger)
			if !ok {
				return access.ErrDenied
			}
			live, err := manager.TransferTag(ctx, o.transferTag(), pin)
			if err != nil {
				return err
			}
			if live != current {
				return errTransferDrift
			}
			if _, err = c.LocalID(ctx, pin); errors.Is(err, engine.ErrMissing) {
				attempted = true
				if err = c.Import(ctx, img, pin); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			attempted = true
			return manager.MoveTransferTag(ctx, o.transferTag(), current, pin)
		})
	}
	if err == nil {
		return "success", "verified"
	}
	if attempted {
		return "review", "lost_receipt"
	}
	if errors.Is(err, errTransferDrift) {
		return "failed", "transfer_target_changed"
	}
	return "failed", "transfer_target_unavailable"
}
