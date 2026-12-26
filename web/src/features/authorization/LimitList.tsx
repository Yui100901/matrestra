import { useState, type ReactNode } from 'react'
import { Button, Input, Pagination, Select } from 'antd'
import type { Limit } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { useNavigation } from '../../patterns/Navigation'
import { matchesSearch } from '../../patterns/search'
import { useListPosition, type Filters } from '../../patterns/visits'
import { Panel, Status } from '../../ui'
import { memberName } from '../account/member'
import { duration } from './GrantPeriod'
import { ScopeDetails, useScopeExpansion } from './ScopeDetails'
import type { Directory } from './shared'
import { limitStatus, states } from './limitStatus'
import s from './access.module.css'

const size = 20
type Criteria = NonNullable<Filters['delegation']>
const empty: Criteria = { member: '', permission: '', source: '', status: '' }

export function LimitRow({ data, entry, status, children, action, expansion }: {
  data: Directory; entry: Limit; status: string; children?: ReactNode; action?: ReactNode
  expansion?: ReturnType<typeof useScopeExpansion>
}) {
  return <div className={s.line} data-list-row={entry.id}>
    <div className={s.grow}>
      {children && <strong>{children}</strong>}
      <div className={s.id}>{entry.permission} v{entry.version} · {entry.automatic ? '自动 · 随管理授权变更' : '手工'}</div>
      <ScopeDetails scope={entry.scope} memory={expansion?.(entry.id)} label={data.scopeLabels.text(entry.scope, [entry.permission])} />
      <div className={s.muted}>{duration(entry.startsAt, entry.endsAt)}</div>
      <CopyableID value={entry.id} label="复制上限编号" />
    </div>
    <Status tone={status === '有效' ? 'success' : 'neutral'}>{status}</Status>
    {action}
  </div>
}

export default function LimitList({ data, now, disabled, withdraw, reload }: {
  data: Directory; now: number; disabled: boolean; withdraw: (l: Limit) => void; reload: () => void
}) {
  const { memory } = useNavigation()
  const expansion = useScopeExpansion()
  const [criteria, set] = useState(memory.filters?.delegation ?? empty)
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [page, flip] = useState(memory.filters?.offset ?? 1)
  const members = new Map(data.members.map(m => [m.id, m]))
  const points = new Map(data.permissions.map(p => [p.id, p]))
  const people = new Map<string, string>()
  const permissions = new Map<string, string>()
  const counts = new Map<string, number>()
  const filtered = data.limits.flatMap(l => {
    const m = members.get(l.memberId)
    const member = m ? memberName(m) : l.memberId
    const p = points.get(l.permission)
    const point = p?.label ?? l.permission
    const source = l.automatic ? '自动' : '手工'
    people.set(l.memberId, member)
    permissions.set(l.permission, p ? point + ' · ' + p.id : l.permission)
    if (criteria.member && l.memberId !== criteria.member || criteria.permission && l.permission !== criteria.permission ||
      criteria.source && source !== criteria.source) return []
    const status = limitStatus(l, p, m?.enabled, now)
    if (keyword.trim() && !matchesSearch(keyword, member, l.memberId, l.id, point, l.permission, 'v' + l.version, source,
      status, ...data.scopeLabels.terms(l.scope, [l.permission]))) return []
    counts.set('', (counts.get('') ?? 0) + 1)
    counts.set(status, (counts.get(status) ?? 0) + 1)
    return criteria.status && criteria.status !== status ? [] : [{ l, status, member, point }]
  }).sort((a, b) => Number(a.l.automatic) - Number(b.l.automatic) || b.l.startsAt - a.l.startsAt || a.l.id.localeCompare(b.l.id))
  const current = Math.min(page, Math.max(1, Math.ceil(filtered.length / size)))
  useListPosition(memory, true, { keyword, delegation: criteria, offset: current })

  function change(next: Partial<Criteria>) {
    set({ ...criteria, ...next })
    flip(1)
  }
  const select = (label: string, key: 'member' | 'permission' | 'source', items: Map<string, string>) =>
    <label className={s.label}>{label}
      <Select aria-label={label} allowClear placeholder="全部" value={criteria[key] || undefined}
        showSearch={{ filterOption: (q, option) => matchesSearch(q, option?.label ?? '', option?.value ?? '') }}
        options={Array.from(items, ([value, label]) => ({ value, label }))}
        optionRender={option => <span className={s.scopeOption}>{option.label}</span>}
        onChange={value => change({ [key]: value ?? '' })} />
    </label>
  return <Panel title={'委派记录 · ' + filtered.length} extra={<Button onClick={reload}>刷新上限</Button>}>
    <div className={s.stack}>
      <div className={s.fields}>
        <label className={s.label}>搜索上限
          <Input aria-label="搜索上限" placeholder="成员、权限、状态、编号或范围" allowClear value={keyword}
            onChange={e => { search(e.target.value); flip(1) }} />
        </label>
        {select('筛选成员', 'member', people)}
        {select('筛选权限', 'permission', permissions)}
        {select('筛选来源', 'source', new Map([['手工', '手工'], ['自动', '自动']]))}
      </div>
      <div role="group" aria-label="筛选状态" className={s.controls}>
        {['', ...states].map(status => <Button key={status} type={criteria.status === status ? 'primary' : 'default'}
          aria-pressed={criteria.status === status} onClick={() => change({ status })}>{(status || '全部') + ' ' + (counts.get(status) ?? 0)}</Button>)}
        <Button onClick={() => { search(''); change(empty) }}>重置筛选</Button>
      </div>
      {!filtered.length && <span className={s.muted}>{data.limits.length ? '没有符合筛选条件的上限。' : '当前没有可见的上限记录。'}</span>}
      <div>
        {filtered.slice((current - 1) * size, current * size).map(({ l, member, point, status }) =>
          <LimitRow key={l.id} expansion={expansion} data={data} entry={l} status={status}
            action={!l.revoked && !l.automatic && <Button danger disabled={disabled} onClick={() => withdraw(l)}>撤回上限</Button>}>
            {member} · {point}
          </LimitRow>)}
      </div>
      <Pagination aria-label="委派记录分页" simple hideOnSinglePage current={current} pageSize={size}
        showSizeChanger={false} total={filtered.length} onChange={flip} />
    </div>
  </Panel>
}
