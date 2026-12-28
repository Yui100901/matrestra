package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Yui100901/matrestra/api"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func LogResource(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) (access.ObjectCheck, error) {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM service_records WHERE space_id=? AND id=?", space, v.Target).Scan(&id)
	return access.ObjectCheck{Point: "services.read", Target: contract.Scope(id)}, err
}

func observationLine(o api.ServiceObservation) string {
	// Historical events already carry the decision made by the sampler.
	// Never reclassify a 503 from the current policy or from HTTP alone.
	quality := map[string]string{"good": "采样有效", "bad": "采样失败", "unavailable": "无采样数据"}[o.Quality]
	if quality == "" {
		quality = "采样质量未知"
	}
	state := map[string]string{
		"status": "状态码异常", "latency": "响应过慢", "timeout": "探测超时", "resolution": "域名解析失败",
		"unreachable": "无法连接", "certificate": "证书校验失败", "certificate_expired": "证书已过期",
		"certificate_expiring": "证书即将到期", "blocked": "访问被阻止", "authentication": "认证失败",
		"fingerprint": "主机指纹变化", "inactive": "采集器停用或授权失效",
	}[o.Cause]
	if state == "" {
		state = "服务状态未知"
		if o.Cause == "" && o.Quality == "good" {
			state = "服务正常"
		}
	}
	if o.Status != 0 {
		state += fmt.Sprintf(" · HTTP %d", o.Status)
	}
	return fmt.Sprintf("%s %s %s · %s · status=%d %d%s stage=%s cause=%s", o.Source, o.Target, state, quality, o.Status, o.Value, o.Unit, o.Stage, o.Cause)
}

// Output only projects monitoring facts. No address, body or external
// error string crosses the module boundary.
func Output(ctx context.Context, tx *sql.Tx, space, id string, cur logs.Cursor) (logs.Batch, error) {
	b := logs.Batch{Next: cur}
	rows, err := tx.QueryContext(ctx, "SELECT seq,sample FROM service_observations WHERE space_id=? AND service_id=? AND seq>? ORDER BY seq LIMIT 129", space, id, cur.Offset)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(b.Lines) == 128 {
			b.More = true
			break
		}
		var raw []byte
		if err := rows.Scan(&b.Next.Offset, &raw); err != nil {
			return b, err
		}
		var o api.ServiceObservation
		if err = json.Unmarshal(raw, &o); err != nil {
			return b, err
		}
		b.Lines = append(b.Lines, logs.Entry{At: o.At, Text: observationLine(o)})
	}
	return b, rows.Err()
}
