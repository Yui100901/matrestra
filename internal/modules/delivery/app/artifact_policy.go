package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type retentionSetting struct {
	Revision int64
	Values   api.RetentionValues
}

type retentionRules struct {
	settings map[api.ArtifactRetentionScope]retentionSetting
	services []api.ProjectService
}

func validRetention(v api.RetentionValues) bool {
	return v == (api.RetentionValues{}) || v.MaxBuilds >= 1 && v.MaxBuilds <= 1000 && v.MaxDays >= 1 && v.MaxDays <= 3650
}

func loadRetention(ctx context.Context, tx *sql.Tx, space, project string) (retentionRules, error) {
	rules := retentionRules{settings: make(map[api.ArtifactRetentionScope]retentionSetting)}
	if project != "" {
		var err error
		rules.services, err = projectServices(ctx, tx, space, project)
		if err != nil {
			return rules, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT project_id,service,environment,revision,max_builds,max_days
        FROM delivery_artifact_retention WHERE space_id=? AND project_id IN ('',?)`, space, project)
	if err != nil {
		return rules, err
	}
	defer rows.Close()
	for rows.Next() {
		var key api.ArtifactRetentionScope
		var entry retentionSetting
		if err = rows.Scan(&key.ProjectID, &key.Service, &key.Environment, &entry.Revision, &entry.Values.MaxBuilds, &entry.Values.MaxDays); err != nil {
			return rules, err
		}
		if !validRetention(entry.Values) {
			return rules, access.ErrConflict
		}
		rules.settings[key] = entry
	}
	return rules, rows.Err()
}

func (r retentionRules) chain(key api.ArtifactRetentionScope) []retentionSetting {
	k := api.ArtifactRetentionScope{}
	values := []retentionSetting{r.settings[k]}
	if key.ProjectID != "" {
		k.ProjectID = key.ProjectID
		values = append(values, r.settings[k])
	}
	if key.Service != "" {
		k.Service = key.Service
		values = append(values, r.settings[k])
	}
	if key.Environment != "" {
		values = append(values, r.settings[key])
	}
	return values
}

func effectiveRetention(chain []retentionSetting) api.RetentionValues {
	v := api.RetentionValues{MaxBuilds: 20, MaxDays: 30}
	for _, item := range chain {
		if item.Values.MaxBuilds > 0 {
			v = item.Values
		}
	}
	return v
}

// A build output can be used by several services. It can be removed only
// when it exceeds the policy for every linked service. This also handles
// services sharing an output but using different build environment rules.
func (r retentionRules) exceeded(v api.Artifact, rank, now int64) string {
	key := api.ArtifactRetentionScope{ProjectID: v.ProjectID}
	reasons := map[string]bool{}
	eligible := func(p api.RetentionValues) bool {
		days := v.CreatedAt < now-p.MaxDays*86400000
		count := rank > p.MaxBuilds
		if days {
			reasons["days"] = true
		}
		if count {
			reasons["count"] = true
		}
		return days || count
	}
	matched := false
	for _, svc := range r.services {
		if !slices.Contains(svc.Products, v.Product.Name) {
			continue
		}
		matched = true
		key.Service, key.Environment = svc.Service, v.Environment
		if !eligible(effectiveRetention(r.chain(key))) {
			return ""
		}
	}
	if !matched && !eligible(effectiveRetention(r.chain(key))) {
		return ""
	}
	if len(reasons) > 1 {
		return "both"
	}
	if reasons["days"] {
		return "days"
	}
	return "count"
}

func (s *Service) retentionPolicy(ctx context.Context, tx *sql.Tx, a access.Subject, key api.ArtifactRetentionScope) (api.ArtifactRetentionPolicy, error) {
	var out api.ArtifactRetentionPolicy
	if (key.Environment != "" && key.Service == "") || (key.Service != "" && key.ProjectID == "") {
		return out, access.ErrInvalid
	}
	out.ArtifactRetentionScope = key
	if key.ProjectID == "" {
		if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
			return out, err
		}
		if err := s.Check(ctx, tx, "platform.modules"); err != nil {
			return out, err
		}
		out.Editable = true
	} else {
		if _, err := s.authorize(ctx, tx, a, key.ProjectID, "delivery.artifacts"); err != nil {
			return out, err
		}
		out.Editable = s.Demand(ctx, tx, "delivery.prune", projects.Scope(key.ProjectID)) == nil
	}
	rules, err := loadRetention(ctx, tx, a.Space, key.ProjectID)
	if err != nil {
		return out, err
	}
	var serviceRevision int64
	if key.Service != "" {
		for _, v := range rules.services {
			if v.Service == key.Service {
				serviceRevision = v.Revision
				break
			}
		}
		if serviceRevision == 0 {
			return out, access.ErrConflict
		}
	}
	if key.Environment != "" {
		if s.CheckEnvironment == nil {
			return out, access.ErrDenied
		}
		if err = s.CheckEnvironment(ctx, tx, a.Space, key.ProjectID, key.Environment); err != nil {
			return out, err
		}
	}
	chain := rules.chain(key)
	// Include ancestors and service generation: reset-to-inherit cannot
	// silently pick up a different policy after the editor was opened.
	b, err := json.Marshal([]any{a.Space, key, serviceRevision, chain})
	if err != nil {
		return out, err
	}
	out.Stamp = fmt.Sprintf("%x", sha256.Sum256(b))
	out.Inherited = effectiveRetention(chain[:len(chain)-1])
	out.Values = rules.settings[key].Values
	out.Effective = effectiveRetention(chain)
	return out, nil
}

func (s *Service) RetentionPolicy(ctx context.Context, in api.ArtifactRetentionScope) (api.ArtifactRetentionPolicy, error) {
	var out api.ArtifactRetentionPolicy
	err := s.LocalRead(ctx, "delivery.retention", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.retentionPolicy(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return api.ArtifactRetentionPolicy{}, err
	}
	return out, nil
}

func (s *Service) SaveRetentionPolicy(ctx context.Context, in api.ArtifactRetentionChange) (api.ArtifactRetentionPolicy, error) {
	var out api.ArtifactRetentionPolicy
	err := s.Run(ctx, "delivery.retention_save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		old, err := s.retentionPolicy(ctx, tx, a, in.ArtifactRetentionScope)
		if err != nil {
			return err
		}
		if !old.Editable {
			return access.ErrDenied
		}
		if old.Stamp != in.Stamp {
			return access.ErrConflict
		}
		if !validRetention(in.Values) {
			return access.ErrInvalid
		}
		if old.Values == in.Values {
			out = old
			return nil
		}
		var revision int64
		if err = tx.QueryRowContext(ctx, `INSERT INTO delivery_artifact_retention(space_id,project_id,service,environment,revision,max_builds,max_days)
            VALUES(?,?,?,?,1,?,?) ON CONFLICT(space_id,project_id,service,environment) DO UPDATE SET
            revision=revision+1, max_builds=excluded.max_builds, max_days=excluded.max_days RETURNING revision`, a.Space, in.ProjectID, in.Service, in.Environment, in.Values.MaxBuilds, in.Values.MaxDays).Scan(&revision); err != nil {
			return err
		}
		out, err = s.retentionPolicy(ctx, tx, a, in.ArtifactRetentionScope)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.retention_save", out.Stamp+"."+strconv.FormatInt(revision, 10))
	})
	if err != nil {
		return api.ArtifactRetentionPolicy{}, err
	}
	return out, nil
}
