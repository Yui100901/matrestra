import { useEffect, useState, type ReactNode } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import { PlusOutlined, SearchOutlined } from '@ant-design/icons'
import type { Account, Binding } from '../../api/generated'
import { bindingStatus } from './bindingStatus'
import CopyableID from '../../patterns/CopyableID'
import { useNavigation, PageLink } from '../../patterns/Navigation'
import { useListPosition, type Filters } from '../../patterns/visits'
import { matchesSearch } from '../../patterns/search'
import { canInspect, memberName } from '../account/member'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { deadline, type Directory, roleName, who } from './shared'
import { ScopeList, useScopeExpansion } from './ScopeDetails'
import { AssignmentButton, coversResource, parameter, targetFor, TargetFilter } from './accessObjects'
import { RecordPages, useRecordPages } from './RecordPages'
import s from './access.module.css'

export type Criteria = NonNullable<Filters['grants']>
const empty: Criteria = { member: '', role: '', group: '', module: '', target: '' }
export function selection(params: URLSearchParams): Criteria {
  return { member: parameter(params, 'member'), role: parameter(params, 'role'), group: parameter(params, 'group'),
    module: parameter(params, 'module'), target: parameter(params, 'target') }
}

type Props = {
  account: Account; data: Directory; now: number; busy: boolean; feedback: ReactNode; owner: string
  assign?: (criteria: Criteria) => void; withdraw?: (binding: Binding) => void
}

export default function GrantList({ account, data, now, busy, feedback, owner, assign, withdraw }: Props) {
  const { params, memory, replaceQuery } = useNavigation()
  const stored = memory.filters?.filter === owner ? memory.filters : undefined
  const [criteria, set] = useState(() => stored?.grants ?? selection(params))
  const [query, search] = useState(stored?.keyword ?? '')
  const pages = useRecordPages(stored)
  const { page, flip, size } = pages
  const expansion = useScopeExpansion()
  const detail = parameter(params, 'binding')
  const ready = data.state === 'ready'
  const { member, role, group } = criteria
  const byId = new Map(data.members.map(m => [m.id, m]))
  const people = new Map(data.members.map(m => [m.id, memberName(m)]))
  if (!account.permissions.includes('iam.members')) {
    for (const b of data.bindings) if (!people.has(b.memberId)) people.set(b.memberId, b.memberId)
  }
  const roles = new Map(data.roles.map(r => [r.id, r]))
  const target = targetFor(data.targets, criteria)
  // A module can expose space permissions as well as object actions.
  // Only the latter can match a concrete target, even for a whole-space grant.
  const objectPoints = target && new Set(data.permissions.filter(p => p.scope === 'object' &&
    p.id.startsWith(target.module + '.')).map(p => p.id))
  const subject = byId.get(member)
  const selectedGroup = data.groups.find(g => g.id === group)
  const invalid = member && !people.has(member) ? '该成员不可用，请重新选择' :
    role && !roles.has(role) ? '该角色不可用，请重新选择' :
    group && !selectedGroup && !data.bindings.some(b => b.groupId === group) ? '该授权组不可用，请重新选择' :
    (criteria.module || criteria.target) && !target ? '原资源不可用，请重新选择' : ''

  const filtered = !ready || invalid ? [] : data.bindings.filter(b => {
    if (detail && b.id !== detail || group && b.groupId !== group || member && b.memberId !== member || role && b.roleId !== role) return false
    const permissions = roles.get(b.roleId)?.permissions ?? []
    if (target && (!permissions.some(id => objectPoints?.has(id)) || !b.scopes.some(sc => coversResource(sc, target)))) return false
    return !query.trim() || matchesSearch(query, people.get(b.memberId) ?? '', b.memberId, b.id, b.roleId, roleName(data, b.roleId),
      ...b.scopes.flatMap(sc => data.scopeLabels.terms(sc, permissions)))
  }).sort((a, b) => b.startsAt - a.startsAt || a.id.localeCompare(b.id))
  const current = ready ? Math.min(page, Math.max(1, Math.ceil(filtered.length / size))) : page
  useListPosition(memory, ready, { filter: owner, keyword: query, grants: criteria, offset: current, recordSize: size })
  useEffect(() => { if (current !== page) flip(current) }, [current, page])
  const header = <PageHeader title="授权记录" description="每条授权都独立记录角色、完整资源范围和有效期。"
    actions={assign && <AssignmentButton state={data.state} blank={!Object.values(criteria).some(Boolean)}
      icon={<PlusOutlined aria-hidden="true" />}
      disabled={busy || !!invalid || !!member && (!subject?.enabled || member === account.member.id)}
      onClick={() => assign(criteria)}>分配角色</AssignmentButton>} />
  if (!ready) return data.state === 'checking' ?
    <div className={s.stack}>{!detail && header}<LoadState state="loading" /></div> : null

  function change(next: Partial<Criteria>) {
    set({ ...criteria, ...next })
    flip(1)
    replaceQuery(q => { for (const key of Object.keys(next)) q.delete(key) })
  }
  function record(b: Binding) {
    const person = who(data, b.memberId)
    const role = roles.get(b.roleId)
    const installation = role?.builtin === 'installation_root'
    const selfAdmin = b.memberId === account.member.id && (role?.builtin === 'space_admin' || role?.builtin === 'platform_admin')
    const label = roleName(data, b.roleId)
    const state = bindingStatus(b, role, byId.get(b.memberId)?.enabled, now)
    const stopped = role?.permissions.some(id => data.permissions.some(p => p.id === id && !p.enabled))
    return <div key={b.id} role="group" aria-label={person + ' · ' + label} className={s.line} data-list-row={b.id}>
      <div className={s.grow + (detail ? '' : ' ' + s.binding)}>
        <div>
          <strong>{person} · {label}</strong>
          {byId.has(b.memberId) && <div className={s.muted}>账号 {byId.get(b.memberId)?.handle}</div>}
        </div>
        <div>
          <ScopeList data={data} scopes={b.scopes} roleId={b.roleId} memory={expansion(b.id)} />
          <span className={s.muted}>{installation ? '安装账号专属' : b.groupId ? '组授权' : '直接授权'} · {deadline(b.startsAt)} 至 {deadline(b.endsAt)}</span>
        </div>
        {stopped && <div className={s.muted}>角色包含停用模块的权限，相应操作当前不可用。</div>}
        {selfAdmin && state === '授权中' && <div className={s.muted}>这是你的管理员授权。系统会保护最后一位管理员，撤回前请确认已有人接管。</div>}
        {detail && <div className={s.stack}>
          <div>授权编号 <CopyableID value={b.id} label="复制授权编号" /></div>
          <div>成员编号 <CopyableID value={b.memberId} label="复制成员编号" /></div>
          <div>角色编号 <CopyableID value={b.roleId} label="复制角色编号" /></div>
          <div className={s.controls}>
            <PageLink to="roles" params={{ role: b.roleId }} label="查看角色" />
            <PageLink to="delegation" params={{ member: b.memberId }} label="核对委派上限" />
            {canInspect(byId.get(b.memberId)) && <PageLink to="effective" params={{ member: b.memberId }} label="试算此成员" />}
          </div>
        </div>}
      </div>
      <Status tone={state === '授权中' ? 'success' : 'neutral'}>{state}</Status>
      {!detail && <PageLink to="grants" params={{ binding: b.id }} label="查看详情" />}
      {b.groupId && <PageLink to="grant-groups" params={{ group: b.groupId }} label="查看授权组" />}
      {withdraw && !b.revoked && !installation && <Button danger={!selfAdmin} disabled={busy} onClick={() => withdraw(b)}>撤回</Button>}
    </div>
  }

  if (detail) return <div className={s.stack}>
    <PageHeader title="授权记录" actions={<PageLink to="grants" label="查看全部授权" />} />
    {feedback}
    {filtered[0] ? <Panel title="授权详情">{record(filtered[0])}</Panel> :
      <Alert type="warning" title="该授权记录不可用，请重新选择" />}
  </div>

  return <div className={s.stack}>
    {header}
    <div className={s.controls}>
      <PageLink to="grant-groups" label="管理授权组" />
      {!invalid && <PageLink to="delegation" params={member ? { member } : undefined} label="核对委派上限" />}
      {canInspect(subject) && !invalid && <PageLink to="effective" params={target ? { member, module: target.module, target: target.id } : { member }} label="试算此成员" />}
      {group && !invalid && <><strong>{selectedGroup?.name ?? '组授权'}</strong><Button onClick={() => change({ group: '' })}>取消组筛选</Button></>}
    </div>
    {feedback}
    <Panel title={'授权明细 · ' + filtered.length} extra={<Button onClick={() => { search(''); change(empty) }}>重置筛选</Button>}>
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.label}>搜索授权
            <Input allowClear aria-label="搜索授权" placeholder="账号、姓名、角色或资源" prefix={<SearchOutlined />} value={query}
              onChange={e => { search(e.target.value); flip(1) }} />
          </label>
          <label className={s.label}>筛选成员
            <Select aria-label="筛选成员" allowClear placeholder="全部成员" showSearch={{ optionFilterProp: 'label' }}
              value={people.has(member) ? member : undefined} onChange={v => change({ member: v ?? '' })}
              options={Array.from(people, ([value, label]) => ({ value, label }))} />
          </label>
          <label className={s.label}>筛选角色
            <Select aria-label="筛选角色" allowClear placeholder="全部角色" showSearch={{ optionFilterProp: 'label' }}
              value={roles.has(role) ? role : undefined} onChange={v => change({ role: v ?? '' })}
              options={data.roles.map(r => ({ value: r.id, label: r.name }))} />
          </label>
          <TargetFilter label="筛选资源" value={target} targets={data.targets} select={change} />
        </div>
        {invalid ? <Alert type="warning" title={invalid} /> : !filtered.length && <LoadState state="empty" />}
        <RecordPages name="授权记录" {...pages} current={current} total={filtered.length}>
          {filtered.slice((current - 1) * size, current * size).map(record)}
        </RecordPages>
      </div>
    </Panel>
  </div>
}
