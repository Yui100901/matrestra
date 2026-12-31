import { useEffect, useState, type ReactNode } from 'react'
import { CloseOutlined } from '@ant-design/icons'
import { Alert, Button, Input, Select } from 'antd'
import type { Limit } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { matchesSearch } from '../../patterns/search'
import { useListPosition, type Filters } from '../../patterns/visits'
import { LoadState, Panel, Status } from '../../ui'
import { memberName } from '../account/member'
import { duration } from './GrantPeriod'
import { ScopeDetails, useScopeExpansion } from './ScopeDetails'
import type { Directory } from './shared'
import { limitStatus, states } from './limitStatus'
import { empty, savedFilters, useRefreshFilters, type Criteria } from './limitFilters'
import { parameter } from './accessObjects'
import { RecordPages, useRecordPages } from './RecordPages'
import s from './access.module.css'
import f from './recordFilters.module.css'

export function LimitRow({ data, entry, status, children, action, expansion }: {
  data: Directory; entry: Limit; status: string; children?: ReactNode; action?: ReactNode
  expansion?: ReturnType<typeof useScopeExpansion>
}) {
  return <div className={s.line} data-list-row={entry.id}>
    <div className={s.grow + (expansion ? ' ' + s.limit : '')}>
      <div>
        {children && <strong>{children}</strong>}
        <div className={s.id}>{entry.permission} v{entry.version} · {entry.automatic ? '自动' : '手工'}
          {entry.automatic && !expansion && ' · 随管理授权变更'}</div>
      </div>
      <div>
        <ScopeDetails scope={entry.scope} memory={expansion?.(entry.id)} label={data.scopeLabels.text(entry.scope, [entry.permission])} />
        <div className={s.muted}>{duration(entry.startsAt, entry.endsAt)}</div>
      </div>
      <CopyableID value={entry.id} label="复制上限编号" />
    </div>
    <Status tone={status === '有效' ? 'success' : 'neutral'}>{status}</Status>
    {action}
  </div>
}

export default function LimitList({ data, now, owner, disabled, withdraw, reload }: {
  data: Directory; now: number; owner: string; disabled: boolean; withdraw?: (l: Limit) => void; reload: () => void
}) {
  const { memory, params, replaceQuery } = useNavigation()
  const expansion = useScopeExpansion()
  const ready = data.state === 'ready'
  const focus = parameter(params, 'member')
  const [initial] = useState(() => {
    const saved = memory.filters ?? savedFilters(owner)
    return saved?.filter === owner ? saved : undefined
  })
  const [criteria, set] = useState<Criteria>(() => {
    const current = initial?.delegation ?? empty
    return focus ? { ...current, member: focus } : current
  })
  const [keyword, search] = useState(initial?.keyword ?? '')
  const pages = useRecordPages(initial)
  const { page, flip, size } = pages
  const [expanded, expand] = useState(false)
  const members = new Map(data.members.map(m => [m.id, m]))
  const points = new Map(data.permissions.map(p => [p.id, p]))
  const people = new Map(data.members.map(m => [m.id, memberName(m)]))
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
  const missing = !!criteria.member && !people.has(criteria.member)
  const current = ready ? Math.min(page, Math.max(1, Math.ceil(filtered.length / size))) : page
  const filters: Filters = { filter: owner, keyword: ready && missing ? '' : keyword, delegation: criteria, offset: current, recordSize: size }
  useListPosition(memory, ready, filters)
  useRefreshFilters(ready && !missing ? filters : undefined)
  useEffect(() => {
    if (current !== page) flip(current)
    if (ready && missing) search('')
  }, [ready, current, page, missing])
  if (!ready) return data.state === 'checking' ? <LoadState state="loading" /> : null

  function change(next: Partial<Criteria>) {
    if (focus && 'member' in next) replaceQuery(q => q.delete('member'))
    set({ ...criteria, ...next })
    flip(1)
  }
  function update(value: string) { search(value); flip(1) }
  const select = (label: string, key: 'member' | 'permission' | 'source', items: Map<string, string>) =>
    <label className={s.label}>{label}
      <Select aria-label={label} allowClear placeholder="全部" value={items.has(criteria[key]) ? criteria[key] : undefined}
        showSearch={{ filterOption: (q, option) => matchesSearch(q, option?.label ?? '', option?.value ?? '') }}
        options={Array.from(items, ([value, label]) => ({ value, label }))}
        optionRender={option => <span className={s.scopeOption}>{option.label}</span>}
        onChange={value => change({ [key]: value ?? '' })} />
    </label>
  const conditions: [string, string, () => void][] = [
    ['搜索', filters.keyword, () => update('')],
    ['成员', criteria.member && (people.get(criteria.member) ?? '成员不可用'), () => change({ member: '' })],
    ['权限', criteria.permission && (permissions.get(criteria.permission) ?? '权限不可用'), () => change({ permission: '' })],
    ['来源', criteria.source, () => change({ source: '' })],
    ['状态', criteria.status, () => change({ status: '' })],
  ]
  return <Panel title={'委派记录 · ' + filtered.length} extra={<Button onClick={reload}>刷新上限</Button>}>
    <div className={f.filters}>
      <div className={f.search}>
        <Input aria-label="搜索上限" placeholder="搜索成员、权限、状态、编号或范围" allowClear maxLength={256}
          value={filters.keyword} onChange={e => update(e.target.value)} />
        <Button className={f.toggle} aria-expanded={expanded} aria-controls="limit-options" onClick={() => expand(!expanded)}>
          {expanded ? '收起筛选' : '更多筛选'}
        </Button>
        <Button onClick={() => { search(''); change(empty); expand(false) }}>重置筛选</Button>
      </div>
      <div id="limit-options" className={s.stack + (expanded ? '' : ' ' + f.folded)}>
        <div className={s.fields}>
          {select('筛选成员', 'member', people)}
          {select('筛选权限', 'permission', permissions)}
          {select('筛选来源', 'source', new Map([['手工', '手工'], ['自动', '自动']]))}
        </div>
        <div role="group" aria-label="筛选状态" className={s.controls}>
          {['', ...states].map(status => <Button key={status} type={criteria.status === status ? 'primary' : 'default'}
            aria-pressed={criteria.status === status} onClick={() => change({ status })}>{(status || '全部') + ' ' + (counts.get(status) ?? 0)}</Button>)}
        </div>
      </div>
      {conditions.some(([, value]) => value) && <div className={f.chips} role="group" aria-label="生效条件">
        {conditions.map(([name, value, remove]) => value && <button type="button" className={f.chip} key={name}
          aria-label={'移除' + name + '条件 ' + value} title={name + ' · ' + value} onClick={remove}>
          <span>{value}</span><CloseOutlined aria-hidden="true" />
        </button>)}
      </div>}
      {missing ? <Alert type="warning" title="该成员不可用，请重新选择" /> :
        !filtered.length && <span className={s.muted}>{data.limits.length ? '没有符合筛选条件的上限。' : '当前没有可见的上限记录。'}</span>}
      {filtered.some(({ l }) => l.automatic) && <span className={s.muted}>自动上限随管理授权变更。</span>}
      <RecordPages name="委派记录" {...pages} current={current} total={filtered.length}>
        {filtered.slice((current - 1) * size, current * size).map(({ l, member, point, status }) =>
          <LimitRow key={l.id} expansion={expansion} data={data} entry={l} status={status}
            action={<>
              <PageLink to="delegation" params={{ limit: l.id }} label="查看详情" />
              {withdraw && !l.revoked && !l.automatic && <Button danger disabled={disabled} onClick={() => withdraw(l)}>撤回上限</Button>}
            </>}>
            {member} · {point}
          </LimitRow>)}
      </RecordPages>
    </div>
  </Panel>
}
