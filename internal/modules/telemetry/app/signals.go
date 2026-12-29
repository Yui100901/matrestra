package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// LogField accepts only a declared structured log event, never arbitrary JSON
// or a property. Other fields in the schema do not enter the log projection.
func LogField(n api.NodeDetail, key string) bool {
	for _, event := range n.Schema.Events {
		if event.Key != key {
			continue
		}
		var level, message bool
		for _, f := range event.Fields {
			if f.Key == "code" && f.Type != "string" {
				return false
			}
			if f.Type == "string" && f.Required {
				level = level || f.Key == "level"
				message = message || f.Key == "message"
			}
		}
		return level && message
	}
	return false
}

type logValue struct {
	Level   string
	Message string
	Code    string
}

func decodeLine(value string) (logValue, bool) {
	var v logValue
	if json.Unmarshal([]byte(value), &v) != nil || !slices.Contains(logs.Levels(), v.Level) {
		return logValue{}, false
	}
	// Keep independently structured, public event codes searchable even when
	// the entire message must be masked. Never search the raw message.
	v.Message = sanitize.Redact(v.Message)
	if v.Code != "" {
		v.Message = sanitize.Redact(v.Code) + " " + v.Message
	}
	v.Message = sanitize.Redact(v.Message)
	return v, true
}

// DeviceLogs reads an authorized source using the ingestion sequence. The
// sample timestamp is retained even when the transport delivers a burst.
func DeviceLogs(ctx context.Context, tx *sql.Tx, space string, n api.Node, field string, cur logs.Cursor) (logs.Batch, error) {
	b := logs.Batch{Next: cur}
	rows, err := tx.QueryContext(ctx, `SELECT seq,sampled_at,value_json FROM telemetry_records
 WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND kind='event' AND field=?
 AND disposition='event' AND quality='good' AND seq>? ORDER BY seq LIMIT 129`, space, n.ID, n.TypeID, n.Version, field, cur.Offset)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for i := 0; rows.Next(); i++ {
		if i == 128 {
			b.More = true
			break
		}
		var at int64
		var raw string
		if err = rows.Scan(&b.Next.Offset, &at, &raw); err != nil {
			return b, err
		}
		if v, ok := decodeLine(raw); ok {
			b.Lines = append(b.Lines, logs.Entry{At: at, Text: v.Level + " " + v.Message})
		}
	}
	return b, rows.Err()
}

type Matches struct {
	Count     int
	Record    string
	SampledAt int64
}

// MatchLogs bounds the read even when there are no matches. An incomplete
// window cannot be reported as an empty one or used to create a notice.
func MatchLogs(ctx context.Context, tx *sql.Tx, space string, n api.Node, generation int64, q logs.Selection, now int64) (Matches, error) {
	var out Matches
	if !q.Valid() {
		return out, access.ErrInvalid
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,sampled_at,value_json,disposition,generation FROM telemetry_records
 WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND kind='event' AND field=?
 AND sampled_at BETWEEN ? AND ? ORDER BY sampled_at DESC,seq DESC LIMIT 513`, space, n.ID, n.TypeID, n.Version, q.Field, now-q.Seconds*1000, now)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	filter := strings.ToLower(q.Contains)
	for i := 0; rows.Next(); i++ {
		if i == 512 {
			return Matches{}, access.ErrLimit
		}
		var id, value, disposition string
		var timestamp, gen int64
		if err = rows.Scan(&id, &timestamp, &value, &disposition, &gen); err != nil {
			return Matches{}, err
		}
		if disposition != "event" || gen != generation {
			continue
		}
		v, ok := decodeLine(value)
		if !ok || v.Level != q.Level || !strings.Contains(strings.ToLower(v.Message), filter) {
			continue
		}
		if out.Count == 0 {
			out.Record, out.SampledAt = id, timestamp
		}
		out.Count++
		if out.Count == q.Limit {
			break
		}
	}
	return out, rows.Err()
}

// PropertyQuality reports no measurement. Use the same candidate set as the
// comparison view, so a newer failed sample cannot revive an older good one.
func PropertyQuality(ctx context.Context, tx *sql.Tx, space string, n api.Node, generation int64, field string, age, now int64) (string, error) {
	// A previous session's rejected sample can have a later device clock
	// than the first trusted reading after reconnect. Restrict candidates
	// before sorting, and keep the time range on the sample index.
	var until int64
	var quality string
	err := tx.QueryRowContext(ctx, `SELECT fresh_until,quality FROM telemetry_records
 WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND kind='property' AND field=?
 AND generation=? AND sampled_at>? AND sampled_at<=? AND (disposition='current' OR reason IN ('quality','stale'))
 ORDER BY sampled_at DESC,seq DESC LIMIT 1`, space, n.ID, n.TypeID, n.Version, field, generation, now-age*1000, now).Scan(&until, &quality)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Earlier generations and expired readings only distinguish a stale
		// property from one that has never supplied an eligible sample.
		var seen bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM telemetry_records
 WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND kind='property' AND field=? AND sampled_at<=?
 AND (disposition='current' OR reason IN ('quality','stale')))`, space, n.ID, n.TypeID, n.Version, field, now).Scan(&seen)
		if err != nil {
			return "", err
		}
		if seen {
			return "stale", nil
		}
		return "missing", nil
	case err != nil:
		return "", err
	case until <= now:
		return "stale", nil
	case quality != "good":
		return "error", nil
	default:
		return "good", nil
	}
}
