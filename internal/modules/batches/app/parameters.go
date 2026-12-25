package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

func parameters(raw string, schemas [][]api.FieldSpec) []api.BatchParameter {
	var values map[string]json.RawMessage
	if len(schemas) == 0 || json.Unmarshal([]byte(raw), &values) != nil {
		return nil
	}
	var result []api.BatchParameter
	for _, key := range slices.Sorted(maps.Keys(values)) {
		p := api.BatchParameter{Key: key}
		var kind string
		for i, fields := range schemas {
			idx := slices.IndexFunc(fields, func(f api.FieldSpec) bool { return f.Key == key })
			if idx < 0 {
				p.Mixed = true
				break
			}
			f := fields[idx]
			if i == 0 {
				kind, p.Unit = f.Type, f.Unit
			}
			if f.Type != kind || f.Unit != p.Unit {
				p.Mixed = true
				break
			}
		}
		if p.Mixed {
			p.Unit = ""
		}
		// Preserve exact numbers. Never copy free text into a list response.
		val := string(values[key])
		if val == "true" || val == "false" || len(val) > 0 && strings.ContainsRune("-0123456789", rune(val[0])) {
			p.Value = val
		}
		result = append(result, p)
	}
	return result
}

// New runs store the projection with their header. For earlier runs, only
// read the distinct input schemas after the full member scope check. Do not
// re-resolve a current device type or touch the run's revision or timestamp.
func (h *header) readParameters(ctx context.Context, tx *sql.Tx) error {
	if h.Summary.Parameters != nil || h.Intent.InputsJSON == "{}" {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT json_extract(CAST(detail AS TEXT),'$.Plan.Spec.inputs') FROM batch_targets WHERE run_id=? AND planned=1`, h.Summary.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var schemas [][]api.FieldSpec
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var fields []api.FieldSpec
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		schemas = append(schemas, fields)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	h.Summary.Parameters = parameters(h.Intent.InputsJSON, schemas)
	return nil
}
