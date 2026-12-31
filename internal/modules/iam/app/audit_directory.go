package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Resolve names in the viewer's current scope. Never infer read permission
// from the right to inspect an audit, role or delegation envelope.
func (s *Service) visibleNodes(ctx context.Context, tx *sql.Tx, a identity, source string) (map[string]module.Target, error) {
	nodes := map[string]module.Target{}
	p, ok := s.objects[source]
	if !ok || source != "nodes" && p.Source != "nodes" {
		return nodes, nil
	}
	allow, err := s.scopeFilterFor(ctx, tx, a, p.Read)
	if errors.Is(err, ErrDenied) {
		return nodes, nil
	}
	if err != nil {
		return nil, err
	}
	targets, err := resolveObjects(ctx, tx, p, a.space.ID)
	if err != nil {
		return nil, err
	}
	for _, v := range targets {
		if v.DisplayName != "" && allow(v.Scope) {
			nodes[v.ID] = v
		}
	}
	return nodes, nil
}

var auditAliases = map[string]string{
	"群控": "batches.", "群组": "batches.", "群组控制": "batches.", "群体控制": "batches.", "批量控制": "batches.", "批量设备动作": "batches.",
	"单控": "actions.", "单台控制": "actions.", "设备动作": "actions.", "单台设备动作": "actions.", "动作回执": "actions.result.",
	"群控完成": "batches.finished.", "群控暂停": "batches.pause", "群控继续": "batches.continue", "人工核对": "actions.reconcile.", "迟到回执": "actions.late.",
	"群控目标已预留": "batches.reserve", "目标预留": "batches.reserve", "预留": "batches.reserve",
	"群控单台动作已排队": "batches.target.queued", "单台排队": "batches.target.queued", "排队": "batches.target.queued",
	"群控批次已放行": "batches.release", "批次放行": "batches.release", "放行": "batches.release",
	"群控单台动作已发送": "batches.target.sent", "设备已收到群控动作": "batches.target.received",
	"群控单台动作成功": "batches.target.succeeded", "单台成功": "batches.target.succeeded",
	"群控批间暂停": "batches.pause.between", "批间暂停": "batches.pause.between",
	"设备交换": "identity.exchange", "设备续期": "identity.device.renew", "登录": "account.login", "退出登录": "account.logout",
}

var deviceActions = map[string]string{"调光": "dim", "重置": "reset", "重启": "restart", "开关": "switch", "开启": "turn_on", "关闭": "turn_off", "设置温度": "set_temperature"}

func (s *Service) auditContext(ctx context.Context, tx *sql.Tx, a identity, f *work.AuditFilter) (map[string]string, error) {
	switch f.Category {
	case "", "people", "devices", "system":
	default:
		return nil, ErrInvalid
	}
	nodes, err := s.visibleNodes(ctx, tx, a, "nodes")
	if err != nil {
		return nil, err
	}
	directory := make(map[string]string, len(nodes)+1)
	for id, node := range nodes {
		directory[id] = node.DisplayName
	}
	directory[a.member.ID] = a.member.DisplayName
	handles := map[string]string{a.member.ID: a.member.Handle}
	err = s.authorize(ctx, tx, a, "iam.members")
	if err != nil && !errors.Is(err, ErrDenied) {
		return nil, err
	}
	members := err == nil
	classify := f.Category == "people" || f.Category == "system"
	if members || classify {
		rows, err := tx.QueryContext(ctx, `SELECT m.id,p.kind,
 CASE WHEN ? AND m.enabled=1 AND p.enabled=1 THEN m.display_name ELSE '' END,
 CASE WHEN ? AND m.enabled=1 AND p.enabled=1 AND p.kind='person' THEN m.handle ELSE '' END
 FROM memberships m JOIN principals p ON m.principal_id=p.id WHERE m.space_id=?`, members, members, a.space.ID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, kind, name, handle string
			if err := rows.Scan(&id, &kind, &name, &handle); err != nil {
				return nil, err
			}
			if handle != "" {
				handles[id] = handle
			}
			if name != "" {
				directory[id] = name
			}
			if kind == "person" && classify {
				f.People = append(f.People, id)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	matching := func(term string) []string {
		if term == "" {
			return nil
		}
		q := strings.ToLower(term)
		var ids []string
		for id, name := range directory {
			if strings.Contains(strings.ToLower(name), q) || strings.Contains(strings.ToLower(handles[id]), q) {
				ids = append(ids, id)
			}
		}
		return ids
	}
	f.Subjects = matching(f.Term("subject"))
	f.Targets = f.Subjects
	if f.Term("target") != f.Term("subject") {
		f.Targets = matching(f.Term("target"))
	}
	q := strings.ToLower(f.Term("action"))
	if q == "" {
		return directory, nil
	}
	f.ActionAlias = auditAliases[q]
	key := deviceActions[q]
	if key == "" {
		for _, v := range deviceActions {
			if q == v {
				key = v
				break
			}
		}
	}
	lookup := s.objects["actions"].AuditOperations
	if key != "" && lookup != nil {
		readable, err := s.visibleNodes(ctx, tx, a, "actions")
		if err != nil {
			return nil, err
		}
		if len(readable) > 0 {
			refs, err := lookup(ctx, tx, a.space.ID, key)
			if err != nil {
				return nil, err
			}
			for id, node := range refs {
				if _, ok := readable[node]; ok {
					f.Operations = append(f.Operations, id)
				}
			}
		}
	}
	return directory, nil
}
