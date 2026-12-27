package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const sampleLimit = 60

// Bound the decimal representation before calculating an exact difference.
// This avoids both binary rounding artifacts and expanding arbitrary exponents.
func number(raw string) (*big.Rat, bool) {
	v := strings.TrimSpace(raw)
	if len(v) == 0 || len(v) > 128 || !json.Valid([]byte(v)) {
		return nil, false
	}
	if _, err := strconv.ParseFloat(v, 64); err != nil {
		return nil, false
	}
	if i := strings.IndexAny(v, "eE"); i >= 0 {
		e, err := strconv.Atoi(v[i+1:])
		if err != nil || e < -400 || e > 400 {
			return nil, false
		}
	}
	return new(big.Rat).SetString(v)
}

func comparableField(f api.FieldSpec) bool {
	return (f.Type == "integer" || f.Type == "number") && strings.TrimSpace(f.Unit) != ""
}

// Only return numeric property keys and units. Never expose connection
// details, action definitions or desired values in the selector.
func (s *Service) ComparisonFields(ctx context.Context, q api.ComparisonNodes) ([]api.ComparisonOptions, error) {
	var out []api.ComparisonOptions
	err := s.Run(ctx, "telemetry.fields", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(q.NodeIDs) < 1 || len(q.NodeIDs) > 8 {
			return access.ErrInvalid
		}
		seen := map[string]bool{}
		for _, id := range q.NodeIDs {
			if id == "" || len(id) > 128 || seen[id] {
				return access.ErrInvalid
			}
			seen[id] = true
			n, err := s.authorized(ctx, tx, a, id, "telemetry.history")
			if err != nil {
				return err
			}
			item := api.ComparisonOptions{NodeID: id, Revision: n.Revision, Name: n.Name, Fields: []api.ComparisonField{}}
			for _, f := range n.Schema.Properties {
				if comparableField(f) {
					item.Fields = append(item.Fields, api.ComparisonField{Key: f.Key, Unit: f.Unit})
				}
			}
			out = append(out, item)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func comparisonUnit(n api.NodeDetail, key string) string {
	for _, f := range n.Schema.Properties {
		if f.Key == key && comparableField(f) {
			return f.Unit
		}
	}
	return ""
}

func sampleWindow(ctx context.Context, tx *sql.Tx, space string, n api.Node, ref api.ObservationSource, generation, from, now int64) (api.ReadingSeries, error) {
	line := api.ReadingSeries{ObservationSource: ref, Name: n.Name, Samples: []api.Reading{}}
	rows, err := tx.QueryContext(ctx, `SELECT id,seq,type_id,capability,field,kind,value_json,sampled_at,received_at,fresh_until,quality,generation,sequence,disposition,reason
 FROM telemetry_records WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND kind='property' AND field=?
 AND sampled_at>=? AND sampled_at<=? ORDER BY sampled_at DESC,seq DESC LIMIT ?`, space, n.ID, n.TypeID, n.Version, ref.Key, from, now, sampleLimit+1)
	if err != nil {
		return line, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(line.Samples) == sampleLimit {
			line.More = true
			break
		}
		item, err := read(rows, now)
		if err != nil {
			return line, err
		}
		line.Samples = append(line.Samples, item)
		// Backfills, retained and out-of-order reports are visible but never
		// displace a current sample. A newer bad sample invalidates comparison
		// until a trusted report arrives, even when the old value is still fresh.
		if line.Current == nil && generation > 0 && item.Generation == generation &&
			(item.Disposition == "current" || item.Reason == "quality" || item.Reason == "stale") {
			line.Current = &item
		}
	}
	if err := rows.Err(); err != nil {
		return line, err
	}
	if err := rows.Close(); err != nil {
		return line, err
	}
	// The display cap must not make a current reading disappear when a
	// device sends a burst of retained or historical observations.
	if line.Current == nil && line.More && generation > 0 {
		row := tx.QueryRowContext(ctx, `SELECT id,seq,type_id,capability,field,kind,value_json,sampled_at,received_at,fresh_until,quality,generation,sequence,disposition,reason
 FROM telemetry_records WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND kind='property' AND field=?
 AND generation=? AND sampled_at>=? AND sampled_at<=? AND (disposition='current' OR reason IN ('quality','stale'))
 ORDER BY sampled_at DESC,seq DESC LIMIT 1`, space, n.ID, n.TypeID, n.Version, ref.Key, generation, from, now)
		item, err := read(row, now)
		if err == nil {
			line.Current = &item
		} else if err != sql.ErrNoRows {
			return line, err
		}
	}
	switch v := line.Current; {
	case len(line.Samples) == 0:
		line.Excluded = "missing"
	case v == nil:
		line.Excluded = "history"
	case v.Quality != "good":
		line.Excluded = "quality"
	case v.Stale:
		line.Excluded = "stale"
	case v.Disposition != "current":
		line.Excluded = "history"
	}
	return line, nil
}

// Compare reads the same snapshot for every authorized series. One unknown
// target or revoked grant invalidates the whole result, including its range.
func (s *Service) Compare(ctx context.Context, q api.CompareReadings) (api.ReadingComparison, error) {
	var out api.ReadingComparison
	err := s.Run(ctx, "telemetry.compare", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(q.Sources) < 2 || len(q.Sources) > 8 || q.Minutes < 1 || q.Minutes > 1440 {
			return access.ErrInvalid
		}
		now := s.Bus.Now().UnixMilli()
		out.To = now
		out.From = now - int64(q.Minutes)*60000
		seen := map[api.ObservationSource]bool{}
		nodes := make([]api.NodeDetail, len(q.Sources))
		for i, source := range q.Sources {
			if seen[source] || source.NodeID == "" || len(source.NodeID) > 128 || source.Key == "" || len(source.Key) > 48 || source.Revision < 1 {
				return access.ErrInvalid
			}
			seen[source] = true
			n, err := s.authorized(ctx, tx, a, source.NodeID, "telemetry.history")
			if err != nil {
				return err
			}
			if n.Revision != source.Revision {
				return access.ErrConflict
			}
			nodes[i] = n
		}
		var low, high *big.Rat
		for i, source := range q.Sources {
			n := nodes[i]
			unit := comparisonUnit(n, source.Key)
			if unit == "" || (i > 0 && out.Unit != unit) {
				return access.ErrInvalid
			}
			out.Unit = unit
			generation, err := s.Generation(ctx, tx, a.Space, n.Node)
			if err != nil {
				return err
			}
			line, err := sampleWindow(ctx, tx, a.Space, n.Node, source, generation, out.From, now)
			if err != nil {
				return err
			}
			if line.Excluded == "" {
				if v, ok := number(line.Current.ValueJSON); ok {
					out.Count++
					if low == nil || low.Cmp(v) > 0 {
						low = v
					}
					if high == nil || high.Cmp(v) < 0 {
						high = v
					}
				} else {
					line.Excluded = "invalid"
				}
			}
			out.Series = append(out.Series, line)
		}
		if out.Count >= 2 {
			difference := new(big.Rat).Sub(high, low)
			digits, _ := difference.FloatPrec()
			out.Difference = difference.FloatString(digits)
		}
		return nil
	})
	if err != nil {
		return api.ReadingComparison{}, err
	}
	return out, nil
}
