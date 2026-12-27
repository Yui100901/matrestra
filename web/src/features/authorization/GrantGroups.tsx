import { useMemo, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { GrantGroup, Role, Scope } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useDraft } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { memberName } from '../account/member'
import { ErrorPanel, pointName, roleName, useChange, useDirectory, who } from './shared'
import ResourceRole from './ResourceRole'
import ScopePicker, { emptyScope } from './ScopePicker'
import { ScopeDetails, ScopeList } from './ScopeDetails'
import { GrantPeriod, type Period, duration, times } from './GrantPeriod'
import { groupEligibility } from './groupEligibility'
import { scopeKey } from './scopeLabels'
import s from './access.module.css'

type Draft = Period & { name: string; original?: GrantGroup; role?: Pick<Role, 'id' | 'revision'>; memberIds: string[]; scopes: Scope[]; scope: Scope }
const initial: Draft = { name: '', memberIds: [], scopes: [], scope: emptyScope, start: '', end: '' }

export default function GrantGroups(props: Context) {
  const { params } = useNavigation()
  const focus = params.get('group')
  const { data, error, reload } = useDirectory(props)
  const [draft, edit] = useState<Draft>()
  const [creating, create] = useState(false)
  const [refreshing, refresh] = useState(false)
  const action = useChange(props, data, reload, id => {
    if (!creating) { edit(undefined); return }
    // A create receipt carries the role ID. New roles always start at v1.
    // Only the exact release in the refreshed directory can be selected.
    edit(current => current && { ...current, role: { id, revision: 1 }, scopes: [], scope: emptyScope })
    create(false)
    window.scrollTo(0, 0)
  })
  async function recheck() {
    refresh(true)
    try { await reload() } finally { refresh(false) }
  }
  const busy = action.busy || refreshing
  useDraft(!!draft)
  const me = props.account.member.id
  const directory = props.account.permissions.includes('iam.members')
  const old = draft?.original
  const { startsAt, endsAt, invalid } = times(draft)
  const until = old?.endsAt ?? endsAt
  const eligibility = useMemo(() => data && groupEligibility(data, me, until), [data, me, until])
  if (!data || !eligibility) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const { roles, permissions } = eligibility
  const role = data.roles.find(r => r.id === draft?.role?.id && r.revision === draft.role.revision)
  const match = roles.find(v => v.role.id === role?.id)
  const choices = match?.choices ?? []
  const members = data.members.filter(m => (m.enabled && !m.installationRoot && m.id !== me && m.id !== old?.ownerId) || old?.memberIds.includes(m.id))
  const stale = !!old && !data.groups.some(g => g.id === old.id && g.revision === old.revision) || !!draft?.role && !role
  const has = (list: Scope[], target: Scope) => list.some(sc => scopeKey(sc) === scopeKey(target))
  const replace = !!draft && (!old || old.scopes.length !== draft.scopes.length || draft.scopes.some(sc => !has(old.scopes, sc)))
  const expands = !!draft && (replace || draft.memberIds.some(id => !old?.memberIds.includes(id)))
  const changed = expands || draft?.memberIds.length !== old?.memberIds.length
  // Preserve the existing ability to withdraw members after ceilings expire.
  const unavailable = expands && role && (!match || (!!until && until <= Date.now()) ||
    draft?.scopes.some(sc => !choices.some(t => scopeKey(t.scope) === scopeKey(sc))))
  const staleMembers = !!draft && expands && draft.memberIds.some(id => id === me || id === old?.ownerId ||
    directory && !members.some(m => m.id === id && m.enabled && !m.installationRoot))
  const ready = roles.some(v => v.choices.length)
  const canDelegate = permissions.some(p => p.assignable)
  const canCreate = canDelegate && props.account.permissions.includes('iam.roles')
  const guidance = !roles.length ? '还没有只含资源权限的已启用角色。空间角色和混合角色不能用于授权组。' :
    ready ? '已有可用的资源角色。' : '当前没有匹配的具体范围，请逐个核对资源角色。'
  const tooMany = !!draft && draft.scopes.length * draft.memberIds.length > 1000
  const groups = data.groups.filter(g => !focus || g.id === focus)
  const label = old ? '编辑授权组' : '新建授权组'
  function prepare() {
    if (!draft || !data || !role || busy || stale || staleMembers || unavailable || invalid || error) return
    const selection = { memberIds: draft.memberIds, scopes: draft.scopes, roleRevision: role.revision }
    void action.preview({ revision: data.revision, ...(old
      ? { updateGroup: { id: old.id, revision: old.revision, ...selection } }
      : { createGroup: { name: draft.name.trim(), roleId: role.id, startsAt, endsAt, ...selection } }) }, label)
  }

  if (creating && draft) return <div className={s.stack}>
    <PageHeader title="授权组" description="先创建资源角色，再返回当前授权组。" />
    <ErrorPanel error={error} reload={recheck} />
    {action.feedback}
    <ResourceRole data={data} eligibility={eligibility} busy={busy} blocked={action.checking || !canCreate || invalid}
      preview={role => void action.preview({ revision: data.revision, create: role }, '新建资源角色')}
      close={() => { action.reset(); create(false); void recheck(); window.scrollTo(0, 0) }} />
    {action.review}
  </div>
  return <div className={s.stack}>
    <PageHeader title="授权组" description="同一角色批量授予多名成员。每个范围都是独立的具体资源，不含未来资源。"
      actions={<Button type="primary" disabled={!!draft || busy || !!error || !canDelegate}
        onClick={() => { action.reset(); edit(initial) }}>新建授权组</Button>} />
    <div className={s.controls}>
      <Button disabled={busy} onClick={() => void recheck()}>刷新角色和范围</Button>
      <PageLink to="grants" label="查看授权明细" />
      {focus && <PageLink to="grant-groups" label="全部授权组" />}
      <PageLink to="delegation" label="核对委派上限" />
    </div>
    {!draft && <Alert type="info" showIcon title={guidance} description={<div className={s.stack}>
      {!canDelegate && <div>{permissions.some(p => p.enabled) ?
        '本人没有可用的资源委派上限，请向管理员申请对应权限、范围和有效期。' :
        '未启用可用的资源模块，请联系管理员核对安装和启用状态。'}</div>}
      {!!roles.length && <details open={!ready}>
        <summary>按角色核对可用范围</summary>
        {roles.map(v => <div key={v.role.id} className={s.line}>
          <strong>{v.role.name} v{v.role.revision}</strong><span className={s.grow}>{v.summary}</span>
        </div>)}
      </details>}
      {!ready && canCreate && <div>{data.targets.length ?
        '点「新建授权组」，填写组名和成员后可直接创建资源角色。' : '请先登记目标资源，再刷新角色和范围。'}</div>}
      <div><PageLink to="roles" label="查看角色" /></div>
    </div>} />}
    <ErrorPanel error={error} reload={recheck} />
    {action.feedback}
    {draft && <Panel title={label}>
      <div className={s.stack} inert={busy}>
        {old ? <div className={s.summary}>{old.name} · {role?.name} v{old.roleRevision} · {duration(old.startsAt, old.endsAt)}
          <div>本次仅调整成员和范围。更换范围会重新生成组内绑定，直接授权不受影响。</div></div> :
          <div className={s.fields}>
            <label className={s.label}>组名称<Input aria-label="组名称" maxLength={64} value={draft.name}
              onChange={e => edit({ ...draft, name: e.target.value })} /></label>
            <label className={s.label}>资源角色<Select aria-label="资源角色" showSearch={{ optionFilterProp: 'label' }}
              disabled={!roles.length} placeholder={roles.length ? '选择角色' : '需先创建资源角色'} value={role?.id} options={roles.map(v => ({ label: v.role.name, value: v.role.id }))}
              onChange={id => edit({ ...draft, role: roles.find(v => v.role.id === id)?.role, scopes: [], scope: emptyScope })} /></label>
          </div>}
        {!old && <div className={s.controls}>
          {canCreate ? <Button disabled={!!error || invalid} onClick={() => { action.reset(); create(true); window.scrollTo(0, 0) }}>创建资源角色并返回</Button> :
            <span>请联系管理员创建资源角色并分配对应的委派上限。</span>}
          {stale && busy && <span>正在重新核对角色和成员</span>}
        </div>}
        {role && <div>角色 v{role.revision} · {role.permissions.map(id => pointName(data, id)).join('、')}</div>}
        <label className={s.label}>组成员 · 最多 100 人
          {directory ? <Select mode="multiple" aria-label="组成员" maxCount={100} showSearch={{ optionFilterProp: 'label' }}
            value={draft.memberIds} options={members.map(m => ({ label: memberName(m), value: m.id }))}
            onChange={memberIds => edit({ ...draft, memberIds })} placeholder="可选多名成员" /> :
            <Select mode="tags" aria-label="组成员编号" maxCount={100} value={draft.memberIds}
              tokenSeparators={[' ', ',', '，', '\n']} placeholder="输入本空间成员编号，按回车添加"
              onChange={ids => edit({ ...draft, memberIds: [...new Set(ids.map(id => id.trim()).filter(Boolean))] })} />}
        </label>
        {staleMembers && <Alert type="warning" title="有成员已停用或不再可选，请移除或重新选择成员。" />}
        {old && !draft.memberIds.length && <Alert showIcon type="warning" title="提交将撤回该组所有成员的组授权。" />}
        {role && <>
          <strong>资源范围 · 已选 {draft.scopes.length} / 100</strong>
          {draft.scopes.map(sc => <div key={scopeKey(sc)} className={s.bar}>
            <div className={s.grow}><ScopeDetails scope={sc} label={data.scopeLabels.text(sc, role.permissions)} /></div>
            <Button onClick={() => edit({ ...draft, scopes: draft.scopes.filter(v => v !== sc) })}>移除范围</Button>
          </div>)}
          {choices.length ? <>
            <div className={s.muted}>{match?.summary}</div>
            <ScopePicker value={draft.scope} targets={choices} change={scope => edit({ ...draft, scope })} />
            <div><Button disabled={draft.scopes.length >= 100 || has(draft.scopes, draft.scope) ||
              !choices.some(t => scopeKey(t.scope) === scopeKey(draft.scope))}
              onClick={() => edit({ ...draft, scopes: [...draft.scopes, draft.scope], scope: emptyScope })}>添加范围</Button></div>
          </> : <Alert type="info" title={match?.summary ?? '角色已停用或不再适用，不能扩大组授权。'} />}
        </>}
        {!old && <GrantPeriod value={draft} change={v => edit({ ...draft, ...v })} />}
        {tooMany && <Alert type="warning" title="成员数与范围数的乘积不能超过 1,000。" />}
        {unavailable && <Alert type="warning" title="请核对角色状态、委派范围和有效期。扩大授权时也会复核原创建者资格。" />}
        {stale && !busy && !error && <Alert type="warning" title={old ? '组或角色修订已变化，请取消后重新核对。' : '角色修订已变化或不可用，请重新选择角色和范围。'} />}
        <div className={s.controls}>
          <Button type="primary" loading={busy} onClick={prepare} disabled={!draft.name.trim() || !role || !changed ||
            !draft.scopes.length || !old && !draft.memberIds.length || invalid || stale || staleMembers || tooMany || !!unavailable || action.checking}>预览组授权</Button>
          <Button disabled={busy} onClick={() => { edit(undefined); action.reset() }}>取消编辑</Button>
        </div>
      </div>
    </Panel>}
    <Panel title={'授权组 · ' + groups.length}>
      {!groups.length && <LoadState state="empty" />}
      {groups.map(g => <div className={s.line} key={g.id} role="group" aria-label={g.name}>
        <div className={s.grow}>
          <strong>{g.name} · 修订 {g.revision}</strong>
          <div>{roleName(data, g.roleId)} v{g.roleRevision} · {g.memberIds.length} 位成员 · {g.scopes.length} 个范围</div>
          <div className={s.muted}>归属人 {who(data, g.ownerId)} · {duration(g.startsAt, g.endsAt)}</div>
          <details><summary>核对成员和范围</summary>
            {g.memberIds.map(id => <div key={id} className={s.bar}>{who(data, id)}
              <PageLink to="effective" params={{ member: id }} label="试算此成员" /></div>)}
            <ScopeList data={data} roleId={g.roleId} scopes={g.scopes} />
          </details>
        </div>
        <PageLink to="grants" params={{ group: g.id }} label="查看组授权" />
        <PageLink to="audit" params={{ target: g.id }} label="组审计" />
        <Button disabled={!!draft} onClick={() => {
          action.reset()
          edit({ ...initial, original: g, name: g.name, role: data.roles.find(r => r.id === g.roleId), memberIds: g.memberIds, scopes: g.scopes })
        }}>编辑授权组</Button>
      </div>)}
    </Panel>
    {action.review}
  </div>
}
