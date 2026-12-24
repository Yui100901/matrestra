package main

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"time"

	wire "github.com/Yui100901/matrestra/protocol/control"
	"github.com/Yui100901/matrestra/sdk/control"
)

func translate(words map[string]string, fallback string) func(string) string {
	return func(key string) string {
		if word, ok := words[key]; ok {
			return word
		}
		return fallback
	}
}

var labels = template.FuncMap{
	"op":   translate(map[string]string{"meeting": "会议模式", "dim": "单次调光"}, "其他操作"),
	"role": translate(map[string]string{"front": "主灯", "side": "辅灯", "probe": "探头", "fan": "风机"}, "设备"),
	"state": translate(map[string]string{
		"accepted": "已受理", "running": "执行中", "success": "全部成功", "partial": "部分成功", "failed": "执行失败",
		"unknown": "结果待核实", "pending": "待执行", "queued": "已排队", "sent": "已发出", "received": "设备已接收",
		"skipped": "已跳过", "blocked": "已阻止", "cancelled": "已取消", "succeeded": "执行成功",
	}, "等待更新"),
	"reason": translate(map[string]string{
		"offline": "设备离线", "revoked": "授权已撤销", "timeout": "响应超时", "output": "返回值无效", "target": "目标执行异常",
		"unsent": "未发出", "transport": "传输异常", "branch": "未选中该分支", "parent": "上游已停止", "route": "通道不可用",
		"changed": "配置已变更", "invalid": "参数无效", "denied": "权限不足", "blocked": "已阻止下发",
	}, "原因未公开"),
	"clock": func(ms int64) string { return time.UnixMilli(ms).Local().Format("15:04:05") },
}

type reading struct{ Name, Value, Note string }

func (p *panel) readings(v wire.Properties) []reading {
	var out []reading
	for _, field := range v.Properties {
		var item reading
		var unit string
		switch {
		case field.Role == "front" && field.Field == "property.brightness":
			item.Name, unit = "主灯亮度", "%"
		case field.Role == "probe" && field.Field == "property.temperature":
			item.Name, unit = "室内温度", " ℃"
		default:
			continue
		}
		var value *float64
		if field.Index != 1 {
			continue
		}
		if field.SampledAt <= 0 || field.Quality != "good" || json.Unmarshal(field.Value, &value) != nil || value == nil {
			item.Value, item.Note = "—", "暂无有效读数"
		} else {
			item.Value = strconv.FormatFloat(*value, 'f', -1, 64) + unit
			item.Note = time.UnixMilli(field.SampledAt).Local().Format("15:04:05") + " 采样"
			if field.Stale {
				item.Note = "已过期 · " + item.Note
			} else if field.Role == "front" && p.Dim > 0 && *value >= float64(p.Min) && *value <= float64(p.Max) && float64(int(*value)) == *value {
				p.Level = int(*value)
			}
		}
		out = append(out, item)
	}
	return out
}

func (p *panel) poll() bool {
	return p.ready && p.Latest != nil && (p.Latest.State == "accepted" || p.Latest.State == "running")
}

type display struct {
	Label, Notice, Expiry string
	Panel                 *panel
	Poll                  bool
	Readings              []reading
}

func (t *tablet) show(ctx context.Context, w http.ResponseWriter) {
	v := display{Label: t.label}
	var snapshot wire.Properties
	if t.session != nil && t.instance != "" && !t.denied {
		if err := t.panel.load(ctx, t.session, t.instance); err != nil {
			t.failed(err)
		} else {
			// Read permission is independent of operation permission.
			if values, err := t.session.Properties(ctx, t.instance); err == nil {
				snapshot = values
			} else {
				var status *control.HTTPError
				if errors.As(err, &status) && status.Status == http.StatusUnauthorized {
					t.failed(err)
				}
			}
		}
		if t.session != nil && !t.denied {
			// Use the fresh reading only as the displayed default. A refresh
			// must not rotate the current form or widen its allowed range.
			view := t.panel
			v.Readings = view.readings(snapshot)
			v.Panel, v.Poll = &view, view.poll()
		}
	}
	if t.session != nil {
		v.Expiry = t.session.ExpiresAt.Local().Format("2006-01-02 15:04:05 MST")
	}
	v.Notice = t.notice
	if !t.denied {
		t.notice = ""
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = page.ExecuteTemplate(w, "page.html", v)
}
