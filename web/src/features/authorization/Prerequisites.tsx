import { useRef } from 'react'
import { Button } from 'antd'
import type { AvailablePermission, Scope } from '../../api/generated'
import { covers, duration } from './GrantPeriod'
import { type Directory, whole } from './shared'
import { LimitRow } from './LimitList'
import { limitStatus } from './limitStatus'
import s from './access.module.css'

// Only inspect what the authorization directory already returned. The target's
// execution rights cannot be inferred from this list of delegation ceilings.
export default function Prerequisites({ data, point, memberId, label, scope, start, end, now, open, expand }: {
  data: Directory; point: AvailablePermission; memberId: string; label: string; scope?: Scope
  start: number; end: number; now: number; open: boolean; expand: (value: boolean) => void
}) {
  const trigger = useRef<HTMLButtonElement>(null)
  const points = new Map(data.permissions.map(p => [p.id, p]))
  const required = new Set(point.requires)
  for (const id of required) {
    for (const dep of points.get(id)?.requires ?? []) required.add(dep)
  }
  const names = [...required].map(id => {
    const p = points.get(id)
    return { id, p, name: p ? p.label + ' · ' + id + ' v' + p.version : id }
  })
  const member = data.members.find(m => m.id === memberId)
  return <div className={s.summary}>
    <div className={s.stack}>
      <span>继续授权需要的前置上限包括{names.map(v => v.name).join('、')}。</span>
      <span className={s.muted}>上限决定能否把权限授予他人。本人执行操作需要另行获得角色授权。核对不会补授任何权限。</span>
      <div><Button ref={trigger} disabled={!memberId} aria-expanded={open}
        onClick={() => expand(!open)}>核对该成员前置上限</Button></div>
      {open && memberId && <section aria-label="该成员前置上限" className={s.stack}>
        <strong>{label}</strong>
        {scope ? <span>草稿范围 · {data.scopeLabels.text(scope, [point.id])} · {duration(start, end)}</span>
          : <span>请先确认草稿范围和有效期。下方仅列出可见记录。</span>}
        {names.map(({ id, p, name }) => {
          const rows = data.limits.filter(l => l.memberId === memberId && l.permission === id)
          const target = p?.scope === 'space' ? whole : scope
          const covered = target && scope && covers(data, memberId, id, target, end)
          return <div key={id}>
            <strong>{name}</strong>
            <div>{!p ? '当前安装未提供此权限。' : !p.enabled ? '请先联系管理员启用所属模块。' :
              !rows.length ? '可见记录中没有该成员的前置上限，请核对成员编号或联系管理员。' : scope &&
                (covered ? '已有有效上限覆盖本次范围和期限。' : '未找到完整覆盖的有效上限，请核对版本、范围和期限。')}</div>
            {p?.scope === 'space' && <span>这项前置权限需要全空间上限。</span>}
            {rows.map(l => <LimitRow key={l.id} data={data} entry={l} status={limitStatus(l, p, member?.enabled, now)} />)}
          </div>
        })}
        <div><Button onClick={() => { expand(false); trigger.current?.focus() }}>返回委派草稿</Button></div>
      </section>}
    </div>
  </div>
}
