package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/licenses/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Keep the review readable and bound the number of recalls in the writer.
// Additional pages always require a new preview and request ID.
const archiveLimit = 20

func archiveCandidates(ctx context.Context, tx *sql.Tx, space string, c api.LicenseChange) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM license_registry
 WHERE space_id=? AND product_id=? AND archived_at=0 AND
 ((status='open' AND activated_at>0 AND expires_at>0 AND expires_at<?)
 OR (? AND status='revoked' AND changed_at>0 AND changed_at<?))
 ORDER BY CASE WHEN status='revoked' THEN changed_at ELSE expires_at END, id LIMIT ?`,
		space, c.ProductID, c.Before, c.IncludeRevoked, c.Before, archiveLimit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Service) planArchives(ctx context.Context, tx *sql.Tx, space string, o *operation) error {
	c := o.Change
	if c.Before > o.now {
		return access.ErrInvalid
	}
	p, err := s.Product(ctx, tx, space, c.ProductID)
	if err != nil {
		return err
	}
	o.ProductRevision = p.Revision
	ids, err := archiveCandidates(ctx, tx, space, c)
	if err != nil {
		return err
	}
	o.batch = &api.LicenseArchiveBatch{Entries: []api.LicenseArchiveEntry{}, More: len(ids) > archiveLimit}
	for _, id := range ids[:min(len(ids), archiveLimit)] {
		v, err := load(ctx, tx, space, api.LicenseRef{ProductID: c.ProductID, ID: id}, o.now)
		if err != nil {
			return err
		}
		ref := v.ExpiresAt
		if c.IncludeRevoked && v.State == "revoked" {
			ref = v.ChangedAt
		} else if v.State != "expired" {
			return access.ErrConflict
		}
		if ref <= 0 || ref >= c.Before {
			return access.ErrConflict
		}

		// Use the same transition, live binding checks, recall and per-license
		// events as an individual archive. Never include cleanup or unarchive.
		change := api.LicenseChange{Action: "archive", ProductID: c.ProductID, ID: id, Revision: v.Revision}
		next, ok := domain.Change(v, change, o.now)
		if !ok {
			return access.ErrConflict
		}
		part := operation{decision: decision{Change: change, Current: &v}, now: o.now, next: &next}
		if err := planDisplacement(ctx, tx, space, &part); err != nil {
			return err
		}
		if len(part.Occupied) > 0 || len(part.Displaced) > 0 {
			return access.ErrConflict
		}
		if err := s.planBindings(ctx, tx, space, &part); err != nil {
			return err
		}
		o.Affected = append(o.Affected, part.Affected...)
		o.archives = append(o.archives, part)
		o.batch.Entries = append(o.batch.Entries, api.LicenseArchiveEntry{
			ID: id, Revision: v.Revision, State: v.State, ReferenceAt: ref, Bindings: len(part.Affected),
		})
	}
	// A client may not turn an old preview into an instruction to sweep
	// whichever rows happen to qualify when the confirmation is consumed.
	if frozen := c.ArchiveBatch; frozen != nil && (frozen.More != o.batch.More || !slices.Equal(frozen.Entries, o.batch.Entries)) {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) applyChanges(ctx context.Context, tx *sql.Tx, a access.Subject, o operation) (api.LicenseResult, error) {
	parts := o.archives
	if o.Change.Action != "archive_batch" {
		parts = []operation{o}
	}
	var out api.LicenseResult
	for _, part := range parts {
		if err := s.applyBindings(ctx, tx, a.Space, part); err != nil {
			return api.LicenseResult{}, err
		}
		v := *part.next
		if err := s.update(ctx, tx, a, "licenses."+part.Change.Action, v, part.Change.Months); err != nil {
			return api.LicenseResult{}, err
		}
		out.IDs = append(out.IDs, v.ID)
		if o.Change.Action != "archive_batch" {
			out.Revision = v.Revision
		}
	}
	return out, nil
}
