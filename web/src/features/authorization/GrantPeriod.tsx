import { Alert, Input } from 'antd'
import type { Scope } from '../../api/generated'
import { type Directory, deadline } from './shared'
import s from './access.module.css'

export type Period = { start: string; end: string }
export function times(period?: Period) {
  const startsAt = period?.start ? Date.parse(period.start) : 0
  const endsAt = period?.end ? Date.parse(period.end) : 0
  const invalid = !Number.isFinite(startsAt + endsAt) || startsAt < 0 || (!!period?.end && endsAt <= Math.max(Date.now(), startsAt))
  return { startsAt, endsAt, invalid }
}

export const duration = (start: number, end: number) => (start ? deadline(start) : '立即') + ' 至 ' + deadline(end)

export function GrantPeriod({ value, change }: { value: Period; change: (v: Period) => void }) {
  return <>
    <div className={s.fields}>
      <label className={s.label}>开始时间（留空立即生效）
        <Input aria-label="开始时间" type="datetime-local" value={value.start} onChange={e => change({ start: e.target.value, end: value.end })} />
      </label>
      <label className={s.label}>结束时间（留空长期有效）
        <Input aria-label="结束时间" type="datetime-local" value={value.end} onChange={e => change({ start: value.start, end: e.target.value })} />
      </label>
    </div>
    {times(value).invalid && <Alert type="error" showIcon title="结束时间须晚于当前和开始时间" />}
  </>
}

// Hints only. The server independently checks the complete tuple and term in its writer.
export function covers(data: Directory, member: string, permission: string, scope: Scope, end: number) {
  const point = data.permissions.find(p => p.id === permission)
  const now = Date.now()
  return point?.enabled && data.limits.some(l => l.memberId === member && l.permission === permission &&
    l.version === point.version && !l.revoked && l.startsAt <= now && (!l.endsAt || l.endsAt > now && !!end && l.endsAt >= end) &&
    (Object.keys(scope) as (keyof Scope)[]).every(k => l.scope[k] === '*' || scope[k] === l.scope[k]))
}
