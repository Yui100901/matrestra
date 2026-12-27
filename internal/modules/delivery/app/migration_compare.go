package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Jenkins observations are human attestations. Matrestra reads its own
// verified bytes, sealed graph inputs and physical target receipts.
func (s *Service) compareJob(ctx context.Context, tx *sql.Tx, a access.Subject, j api.JobMigration, c api.JobComparison) (api.MigrationWitness, []string, error) {
	var w api.MigrationWitness
	if s.Graph == nil || !domain.ValidComparison(j.Inventory, c) {
		return w, nil, access.ErrInvalid
	}
	v, err := s.readOriginal(ctx, tx, a.Space, api.ArtifactRef{ProjectID: j.ProjectID, ID: c.ArtifactID})
	if err != nil {
		return w, nil, err
	}
	m := v.Meta
	input := contract.Comparison{RunID: m.RunID, Repository: m.Repository, Expected: c.Parameters}
	for _, p := range j.Inventory.Parameters {
		input.Ports = append(input.Ports, api.GraphPort{Name: p.Name, Kind: p.Kind})
	}
	run, err := s.Graph.Evidence(ctx, tx, a, input)
	if err != nil {
		return w, nil, err
	}
	if run.Graph.ID != m.GraphID || run.Graph.Version != m.Version || run.InputDigest != m.InputDigest {
		return w, nil, access.ErrConflict
	}
	w = api.MigrationWitness{RunID: m.RunID, GraphID: m.GraphID, Version: m.Version, InputDigest: m.InputDigest, Digest: m.Digest}
	for _, pin := range m.Pins {
		if pin.Alias == c.Alias {
			w.Commit = pin.Commit
		}
	}
	blockers := domain.InventoryBlockers(j.Inventory)
	if w.Commit != c.Commit {
		blockers = append(blockers, "commit")
	}
	if !run.Matched {
		blockers = append(blockers, "parameters")
	}
	if w.Digest != c.Digest {
		blockers = append(blockers, "content")
	}
	if !c.TestsPassed {
		blockers = append(blockers, "tests")
	}
	if !c.BusinessPassed {
		blockers = append(blockers, "business")
	}
	if c.DeploymentID == "" {
		return w, blockers, nil
	}
	d, err := loadDispatch(ctx, tx, a.Space, c.DeploymentID)
	if err != nil {
		return w, nil, err
	}
	if d.Input.ProjectID != j.ProjectID || d.Target.Stage != "test" || d.ReleaseID != "" || d.RunID == "" || s.Use == nil || s.Use(ctx, tx, a, d.Target.Machine) != nil {
		return w, nil, access.ErrDenied
	}
	w.DeploymentID, w.TargetID, w.DeployRunID = d.ID, d.Target.ID, d.RunID
	w.DeployGraphID, w.DeployVersion = m.GraphID, m.Version
	if d.RunID != m.RunID {
		child, err := s.Graph.Evidence(ctx, tx, a, contract.Comparison{RunID: d.RunID, Parent: m.RunID})
		if err != nil {
			return w, nil, err
		}
		if !child.Matched {
			blockers = append(blockers, "upstream")
		}
		w.DeployGraphID, w.DeployVersion = child.Graph.ID, child.Graph.Version
	}
	if d.Artifact.ID != m.ID || d.Status != "success" || !d.Healthy || d.After != domain.Expected(d.ID, m) {
		blockers = append(blockers, "deployment")
	}
	return w, blockers, nil
}
