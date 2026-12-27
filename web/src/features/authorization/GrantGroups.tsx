import { useMemo, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { Alert, Button } from 'antd'
import { PageLink } from '../../patterns/Navigation'
import { useDraft } from '../../patterns/useDraft'
import { LoadState, PageHeader, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { ErrorPanel, roleName, useChange, useDirectory } from './shared'
import ResourceRole from './ResourceRole'
import { duration, times } from './GrantPeriod'
import { groupEligibility } from './groupEligibility'
import { initial, validateGroup, type GroupDraft } from './groupDraft'
import { scopeKey } from './scopeLabels'
import GrantGroupDetail, { groupState } from './GrantGroupDetail'
import GrantGroupEditor from './GrantGroupEditor'
import InstanceList from './InstanceList'
import { useInstancePath } from './useInstancePath'
import { useGrantClock } from './useGrantClock'
import s from './access.module.css'

export default function GrantGroups(props: Context) {
  const path = useInstancePath('group')
  const { data, error, reload } = useDirectory(props)
  const [draft, edit] = useState<GroupDraft | undefined>(() => path.creating ? initial : undefined)
  const [creating, create] = useState<string[]>()
  const [refreshing, refresh] = useState(false)
  const editButton = useRef<HTMLButtonElement>(null)
  useDraft(!!draft)
  const me = props.account.member.id
  const directory = props.account.permissions.includes('iam.members')
  const old = draft?.original
  const { startsAt, endsAt, invalid } = times(draft)
  const until = old?.endsAt ?? endsAt
  const now = useGrantClock(data, me, until, reload)
  const eligibility = useMemo(() => data && groupEligibility(data, me, until, draft?.device), [data, me, until, draft?.device])
  const selection = data && draft && eligibility && validateGroup(data, draft, eligibility, me, directory, until, now)
  const canDelegate = !!eligibility?.resources.some(p => p.assignable)
  const canCreate = canDelegate && props.account.permissions.includes('iam.roles')
  const unavailable = invalid || (creating ? !canCreate || !eligibility?.check(creating).choices.length : !!selection?.blocked)
  const action = useChange(props, data, reload, id => {
    if (!creating) {
      edit(undefined)
      path.open(id)
    } else {
      // A new definition has revision 1. Never substitute a concurrent edit.
      // Only the device-first flow has an independently chosen scope.
      edit(current => current && { ...current, role: { id, revision: 1 },
        scopes: current.device ? [current.device.scope] : [], scope: initial.scope, pending: undefined, basis: {} })
      create(undefined)
    }
    window.scrollTo(0, 0)
  }, unavailable)
  async function recheck() {
    refresh(true)
    try { await reload() } finally { refresh(false) }
  }
  const busy = action.busy || refreshing
  if (!data || !eligibility) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const group = data.groups.find(g => g.id === path.id)
  const { roles, resources } = eligibility
  const ready = roles.some(v => v.choices.length)
  const guidance = !roles.length ? '还没有只含资源权限的已启用角色。空间角色和混合角色不能用于授权组。' :
    ready ? '已有可用的资源角色。' : '当前没有匹配的具体范围，请逐个核对资源角色。'
  function cancel() {
    action.reset()
    flushSync(() => edit(undefined))
    if (path.creating) path.list()
    else editButton.current?.focus()
  }
  function prepare() {
    if (!draft || !data || !selection?.role || busy || action.checking) return
    const role = selection.role
    const next = { memberIds: draft.memberIds, scopes: draft.scopes, roleRevision: role.revision }
    void action.preview({ revision: data.revision, ...(old
      ? { updateGroup: { id: old.id, revision: old.revision, ...next } }
      : { createGroup: { name: draft.name.trim(), roleId: role.id, startsAt, endsAt, ...next } }) }, old ? '编辑授权组' : '新建授权组')
  }

  if (creating && draft) return <div className={s.stack}>
    <PageHeader title="授权组" description="先创建资源角色，再返回当前授权组。" />
    <ErrorPanel error={error} reload={recheck} />
    {action.feedback}
    <ResourceRole data={data} eligibility={eligibility} busy={busy} blocked={action.checking} selected={creating} select={create}
      initialQuery={draft.permissionQuery} deviceFirst={draft.deviceFirst}
      save={role => void action.preview({ revision: data.revision, create: role }, '新建资源角色')}
      close={() => { action.reset(); create(undefined); void recheck(); window.scrollTo(0, 0) }} />
    {action.review}
  </div>
  return <div className={s.stack}>
    <PageHeader title="授权组" description="同一角色批量授予多名成员。每个范围都是独立的具体资源，不含未来资源。"
      actions={!draft && <Button type="primary" data-list-row="new-group" disabled={busy || action.checking || !canDelegate}
        onClick={path.start}>新建授权组</Button>} />
    <div className={s.controls}>
      <Button disabled={busy} onClick={() => void recheck()}>刷新角色和范围</Button>
      {!draft && <>
        {path.targeted && <Button onClick={path.list}>全部授权组</Button>}
        <PageLink to="grants" label="查看授权明细" />
        <PageLink to="delegation" label="核对委派上限" />
      </>}
    </div>
    <ErrorPanel error={error} reload={recheck} />
    {action.feedback}
    {draft && selection ? <GrantGroupEditor data={data} draft={draft} edit={edit} eligibility={eligibility} selection={selection}
      directory={directory} busy={old ? action.busy : busy} blocked={data.state !== 'ready' || invalid} canCreate={canCreate} prepare={prepare}
      create={() => { action.reset(); create([]); window.scrollTo(0, 0) }} cancel={cancel} /> :
      group ? <GrantGroupDetail data={data} group={group} now={now} editButton={editButton} disabled={action.busy} edit={() => {
        // Opening a local draft must not lose a click or focus when the
        // directory refreshes. The editor masks it until the read finishes.
        action.reset()
        const points = data.roles.find(r => r.id === group.roleId)?.permissions ?? []
        const basis = Object.fromEntries(group.scopes.map(sc => [scopeKey(sc), eligibility.basis(sc, points)]))
        edit({ ...initial, original: group, basis, name: group.name, role: { id: group.roleId, revision: group.roleRevision },
          memberIds: group.memberIds, scopes: group.scopes })
      }} /> :
      <>
        {path.targeted && !busy && !action.checking && <Alert type="warning" showIcon title="授权组不可用，请重新选择。" />}
        <InstanceList label="授权组" items={data.groups} open={path.open}
          terms={g => [roleName(data, g.roleId), g.roleId, groupState(g, now)]}
          summary={g => <>
            <span className={s.head}><strong>{g.name}</strong><Status>{groupState(g, now)}</Status></span>
            <span>{roleName(data, g.roleId)} v{g.roleRevision} · {g.memberIds.length} 位成员 · {g.scopes.length} 个范围</span>
            <span className={s.muted}>修订 {g.revision} · {duration(g.startsAt, g.endsAt)}</span>
          </>} />
      </>}
    {!draft && (!group || !canDelegate) && <Alert type="info" showIcon title={guidance} description={<div className={s.stack}>
      {!canDelegate && <div>{resources.some(p => p.enabled) ?
        '本人没有可用的资源委派上限，请向管理员申请对应权限、范围和有效期。' :
        '未启用可用的资源模块，请联系管理员核对安装和启用状态。'}</div>}
      {!!roles.length && <details open={!ready}>
        <summary>按角色核对可用范围</summary>
        {roles.map(v => <div key={v.role.id} className={s.line}>
          <strong>{v.role.name} v{v.role.revision}</strong><span className={s.grow}>{v.summary}</span>
        </div>)}
      </details>}
      {!ready && canCreate && <div>点「新建授权组」，填写组名和成员后可选择已有设备或创建资源角色。</div>}
      <div><PageLink to="roles" label="查看角色" /></div>
    </div>} />}
    {action.review}
  </div>
}
