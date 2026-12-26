import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import { PlusOutlined, SearchOutlined } from '@ant-design/icons'
import type { Role, Scope } from '../../api/generated'
import EditorModal from '../../patterns/EditorModal'
import { useDraft } from '../../patterns/useDraft'
import { useNavigation, PageLink } from '../../patterns/Navigation'
import { matchesMember, memberName } from '../account/member'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { deadline, ErrorPanel, roleName, useChange, useDirectory, who, whole } from './shared'
import { GrantPeriod, times } from './GrantPeriod'
import ScopePicker, { emptyScope } from './ScopePicker'
import { ScopeList, useScopeExpansion } from './ScopeDetails'
import { scopeKey, wildcard } from './scopeLabels'
import s from './access.module.css'

type Selection = { member: string; role?: Role; scope: Scope; all: boolean; start: string; end: string }
const initial: Selection = { member: '', scope: emptyScope, all: false, start: '', end: '' }

export default function Grants(props: Context) {
  const { params } = useNavigation()
  const group = params.get('group')
  const focus = props.account.permissions.includes('iam.members') ? params.get('member') : null
  const { data, error, reload } = useDirectory(props)
  const [query, search] = useState('')
  const expansion = useScopeExpansion()
  const [draft, edit] = useState<Selection>()
  const action = useChange(props, data, reload, () => edit(undefined))
  const changed = !!draft && (!!draft.role || !!draft.start || !!draft.end || (!focus && !!draft.member))
  const discard = useDraft(changed)
  function cancel() {
    if (action.busy) return
    const close = () => { action.reset(); edit(undefined) }
    if (changed) discard(close, '关闭后将丢失本次填写的授权内容。', '放弃分配')
    else close()
  }
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const members = data.members.filter(m => m.enabled && m.id !== props.account.member.id)
  const usable = data.roles.filter(r => r.builtin !== 'installation_root' && r.state === 'active' && r.permissions.length &&
    r.permissions.every(id => data.permissions.some(p => p.enabled && p.id === id)))
  const role = draft?.role
  const stale = !!role && !usable.some(r => r.id === role.id && r.revision === role.revision)
  const points = data.permissions.filter(p => role?.permissions.includes(p.id))
  const space = points.some(p => p.scope === 'space')
  const targets = data.targets.filter(t => points.some(p => p.id.startsWith(t.module + '.')))
  const validScope = draft && (draft.all || targets.some(t => !wildcard(t.scope) && scopeKey(t.scope) === scopeKey(draft.scope)))
  const { startsAt: start, endsAt: end, invalid: badTime } = times(draft)
  const byId = new Map(data.members.map(m => [m.id, m]))
  const person = focus ? byId.get(focus) : undefined
  const filtered = data.bindings.filter(b => {
    if (group && b.groupId !== group) return false
    if (focus && b.memberId !== person?.id) return false
    if (!query.trim()) return true
    const member = byId.get(b.memberId)
    const permissions = data.roles.find(r => r.id === b.roleId)?.permissions ?? []
    return (member && matchesMember(member, query)) || [roleName(data, b.roleId), b.memberId, ...b.scopes.flatMap(sc => data.scopeLabels.terms(sc, permissions))]
      .some(v => v.toLowerCase().includes(query.trim().toLowerCase()))
  }).sort((a, b) => b.startsAt - a.startsAt)

  return <div className={s.stack}>
    <PageHeader title="授权记录" description="每条授权都独立记录角色、完整资源范围和有效期。"
      actions={props.account.permissions.includes('iam.members') && <Button type="primary" icon={<PlusOutlined aria-hidden="true" />}
        disabled={!!draft || !!focus && !members.some(m => m.id === focus)}
        onClick={() => { action.reset(); edit({ ...initial, member: person?.id ?? '' }) }}>分配角色</Button>} />
    <div className={s.controls}>
      <PageLink to="grant-groups" label="管理授权组" />
      <PageLink to="delegation" label="核对委派上限" />
      {group && <><strong>{data.groups.find(g => g.id === group)?.name ?? '授权组不可用'}</strong>
        <PageLink to="grants" label="取消组筛选" /></>}
    </div>
    {focus && <div className={s.bar}>
      <strong>{person ? memberName(person) : '该成员不可用，请重新选择'}</strong>
      {person?.enabled && <PageLink to="effective" params={{ member: person.id }} label="试算此成员" />}
      <PageLink to="grants" label="查看全部授权" />
    </div>}
    {!draft && <><ErrorPanel error={error} reload={reload} />{action.feedback}</>}
    {draft && !action.review && <EditorModal title="分配角色" width={720} confirmLoading={action.busy}
      onCancel={cancel} cancelText="取消分配" okText="预览授权"
      okButtonProps={{ disabled: action.checking || !role || stale || !members.some(m => m.id === draft.member) || !validScope || badTime }}
      onOk={() => role && void action.preview({ revision: data.revision,
        grant: { memberId: draft.member, roleId: role.id, roleRevision: role.revision, startsAt: start,
          endsAt: end, scopes: [draft.all ? whole : draft.scope] } }, '分配角色')}>
      <div className={s.stack}>
        <ErrorPanel error={error} reload={reload} />
        {action.feedback}
        <div className={s.fields}>
          <label className={s.label}>成员
            <Select aria-label="成员" disabled={!!focus} placeholder="选择其他成员" showSearch={{ optionFilterProp: 'label' }}
              value={draft.member || undefined} onChange={member => edit({ ...draft, member })}
              options={members.map(m => ({ value: m.id, label: memberName(m) }))} />
          </label>
          <label className={s.label}>角色
            <Select aria-label="角色" placeholder="选择已启用的角色" showSearch={{ optionFilterProp: 'label' }} value={role?.id}
              onChange={id => edit({ ...draft, role: usable.find(r => r.id === id), all: false, scope: emptyScope })}
              options={usable.map(r => ({ value: r.id, label: r.name }))} />
          </label>
        </div>
        {stale && <Alert type="warning" showIcon title="角色已变化，请重新选择并核对范围" />}
        {role && <>
          <div className={s.summary}>{points.map(p => p.label).join('、')}</div>
          <Checkbox checked={draft.all} onChange={e => edit({ ...draft, all: e.target.checked, scope: emptyScope })}>
            授予全空间范围（包括未来资源）
          </Checkbox>
          {!draft.all && (space ? <Alert showIcon type="info" title="当前角色包含空间级权限，需明确确认全空间范围" />
            : <ScopePicker value={draft.scope} targets={targets} change={scope => edit({ ...draft, scope })} />)}
        </>}
        <GrantPeriod value={draft} change={v => edit({ ...draft, ...v })} />
      </div>
    </EditorModal>}
    <Panel title={'授权明细 · ' + filtered.length} extra={<Input allowClear style={{ maxWidth: '100%', width: 260 }}
      aria-label="搜索授权" placeholder="账号、姓名、角色或资源" prefix={<SearchOutlined />} value={query} onChange={e => search(e.target.value)} />}>
      {!filtered.length && <LoadState state="empty" />}
      {filtered.map(b => {
        const member = who(data, b.memberId)
        const builtin = data.roles.find(r => r.id === b.roleId)?.builtin
        const installation = builtin === 'installation_root'
        const selfAdmin = b.memberId === props.account.member.id && (builtin === 'space_admin' || builtin === 'platform_admin')
        const label = roleName(data, b.roleId)
        const state = b.revoked ? '已撤回' : b.endsAt && b.endsAt <= Date.now() ? '已过期' :
          b.startsAt > Date.now() ? '待生效' : data.roles.find(r => r.id === b.roleId)?.state !== 'active' ? '角色停用' :
          data.members.find(m => m.id === b.memberId)?.enabled === false ? '成员禁用' : '授权中'
        return <div key={b.id} role="group" aria-label={member + ' · ' + label} className={s.line}>
          <div className={s.grow}>
            <strong>{member} · {label}</strong>
            {byId.has(b.memberId) && <div className={s.muted}>账号 {byId.get(b.memberId)?.handle}</div>}
            <ScopeList data={data} scopes={b.scopes} roleId={b.roleId} memory={expansion(b.id)} />
            <span className={s.muted}>{installation ? '安装账号专属' : b.groupId ? '组授权' : '直接授权'} · {deadline(b.startsAt)} 至 {deadline(b.endsAt)}</span>
            {selfAdmin && state === '授权中' && <div className={s.muted}>这是你的管理员授权。系统会保护最后一位管理员，撤回前请确认已有人接管。</div>}
          </div>
          {b.groupId && <PageLink to="grant-groups" params={{ group: b.groupId }} label="查看授权组" />}
          <Status tone={state === '授权中' ? 'success' : 'neutral'}>{state}</Status>
          {!b.revoked && !installation && <Button danger={!selfAdmin} disabled={!!draft || action.busy || action.checking}
            onClick={() => void action.preview({ revision: data.revision, withdraw: { id: b.id, revision: b.revision } }, '撤回授权')}>撤回</Button>}
        </div>
      })}
    </Panel>
    {action.review}
  </div>
}
