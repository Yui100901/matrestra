import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { GrantGroup, Role, Scope } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useDraft } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { memberName } from '../account/member'
import { ErrorPanel, pointName, roleName, scopeName, useChange, useDirectory, who } from './shared'
import ScopePicker, { emptyScope } from './ScopePicker'
import { ScopeDetails, ScopeList } from './ScopeDetails'
import { GrantPeriod, type Period, covers, duration, times } from './GrantPeriod'
import s from './access.module.css'

type Draft = Period & { name: string; original?: GrantGroup; role?: Role; memberIds: string[]; scopes: Scope[]; scope: Scope }
const initial: Draft = { name: '', memberIds: [], scopes: [], scope: emptyScope, start: '', end: '' }

export default function GrantGroups(props: Context) {
  const { params } = useNavigation()
  const focus = params.get('group')
  const { data, error, reload } = useDirectory(props)
  const [draft, edit] = useState<Draft>()
  const action = useChange(props, data, reload, () => edit(undefined))
  useDraft(!!draft)
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const me = props.account.member.id
  const directory = props.account.permissions.includes('iam.members')
  const old = draft?.original
  const role = draft?.role
  const roles = data.roles.filter(r => r.state === 'active' && r.permissions.length > 0 && r.builtin !== 'installation_root' &&
    r.permissions.every(id => data.permissions.some(p => p.id === id && p.scope === 'object' && p.assignable)))
  const members = data.members.filter(m => (m.enabled && !m.installationRoot && m.id !== me && m.id !== old?.ownerId) || old?.memberIds.includes(m.id))
  const stale = !!old && !data.groups.some(g => g.id === old.id && g.revision === old.revision) ||
    !!role && !data.roles.some(r => r.id === role.id && r.revision === role.revision)
  const { startsAt, endsAt, invalid } = times(draft)
  const until = old?.endsAt ?? endsAt
  const modules = new Set(role?.permissions.map(id => id.split('.')[0]))
  const scopes = new Map<string, Set<string>>()
  const targets = data.targets.filter(t => modules.has(t.module) && !Object.values(t.scope).includes('*'))
  for (const t of targets) {
    const key = scopeName(t.scope)
    if (!scopes.has(key)) scopes.set(key, new Set())
    scopes.get(key)!.add(t.module)
  }
  const choices = targets.filter(t => scopes.get(scopeName(t.scope))?.size === modules.size && t.module === role?.permissions[0]?.split('.')[0])
  const has = (list: Scope[], target: Scope) => list.some(sc => scopeName(sc) === scopeName(target))
  const replace = !!draft && (!old || old.scopes.length !== draft.scopes.length || draft.scopes.some(sc => !has(old.scopes, sc)))
  const expands = !!draft && (replace || draft.memberIds.some(id => !old?.memberIds.includes(id)))
  const changed = expands || draft?.memberIds.length !== old?.memberIds.length
  const unavailable = expands && role && (!roles.some(r => r.id === role.id) ||
    (!!until && until <= Date.now()) || draft?.scopes.some(sc => !choices.some(t => scopeName(t.scope) === scopeName(sc)) ||
      role.permissions.some(id => !covers(data, me, id, sc, until))))
  const tooMany = !!draft && draft.scopes.length * draft.memberIds.length > 1000
  const groups = data.groups.filter(g => !focus || g.id === focus)
  const label = old ? '编辑授权组' : '新建授权组'
  function prepare() {
    if (!draft || !data || !role) return
    const selection = { memberIds: draft.memberIds, scopes: draft.scopes, roleRevision: role.revision }
    void action.preview({ revision: data.revision, ...(old
      ? { updateGroup: { id: old.id, revision: old.revision, ...selection } }
      : { createGroup: { name: draft.name.trim(), roleId: role.id, startsAt, endsAt, ...selection } }) }, label)
  }

  return <div className={s.stack}>
    <PageHeader title="授权组" description="同一角色批量授予多名成员。每个范围都是独立的具体资源，不含未来资源。"
      actions={<Button type="primary" disabled={!!draft || !roles.length || !data.targets.length}
        onClick={() => { action.reset(); edit(initial) }}>新建授权组</Button>} />
    <div className={s.controls}>
      <PageLink to="grants" label="查看授权明细" />
      {focus && <PageLink to="grant-groups" label="全部授权组" />}
      <PageLink to="delegation" label="核对委派上限" />
    </div>
    {(!roles.length || !data.targets.length) && <Alert type="info" title="需先准备可委派的资源角色和已启用模块下的具体资源。"
        action={<PageLink to="roles" label="查看角色" />} />}
    <ErrorPanel error={error} reload={reload} />
    {action.feedback}
    {draft && <Panel title={label}>
      <div className={s.stack}>
        {old ? <div className={s.summary}>{old.name} · {role?.name} v{old.roleRevision} · {duration(old.startsAt, old.endsAt)}
          <div>本次仅调整成员和范围。更换范围会重新生成组内绑定，直接授权不受影响。</div></div> :
          <div className={s.fields}>
            <label className={s.label}>组名称<Input aria-label="组名称" maxLength={64} value={draft.name}
              onChange={e => edit({ ...draft, name: e.target.value })} /></label>
            <label className={s.label}>资源角色<Select aria-label="资源角色" showSearch={{ optionFilterProp: 'label' }}
              placeholder="选择角色" value={role?.id} options={roles.map(r => ({ label: r.name, value: r.id }))}
              onChange={id => edit({ ...draft, role: roles.find(r => r.id === id), scopes: [], scope: emptyScope })} /></label>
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
        {old && !draft.memberIds.length && <Alert showIcon type="warning" title="提交将撤回该组所有成员的组授权。" />}
        {role && <>
          <strong>资源范围 · 已选 {draft.scopes.length} / 100</strong>
          {draft.scopes.map(sc => <div key={scopeName(sc)} className={s.bar}>
            <div className={s.grow}><ScopeDetails scope={sc} label={data.scopeLabels.text(sc, role.permissions)} /></div>
            <Button onClick={() => edit({ ...draft, scopes: draft.scopes.filter(v => v !== sc) })}>移除范围</Button>
          </div>)}
          {choices.length ? <>
            <ScopePicker value={draft.scope} targets={choices} change={scope => edit({ ...draft, scope })} />
            <div><Button disabled={draft.scopes.length >= 100 || has(draft.scopes, draft.scope) ||
              !choices.some(t => scopeName(t.scope) === scopeName(draft.scope))}
              onClick={() => edit({ ...draft, scopes: [...draft.scopes, draft.scope], scope: emptyScope })}>添加范围</Button></div>
          </> : <Alert type="info" title="当前没有能够同时覆盖角色全部权限的具体资源，请核对模块和委派上限。" />}
        </>}
        {!old && <GrantPeriod value={draft} change={v => edit({ ...draft, ...v })} />}
        {tooMany && <Alert type="warning" title="成员数与范围数的乘积不能超过 1,000。" />}
        {unavailable && <Alert type="warning" title="请核对角色状态、委派范围和有效期。扩大授权时也会复核原创建者资格。" />}
        {stale && <Alert type="warning" title="组或角色修订已变化，请取消后重新核对。" />}
        <div className={s.controls}>
          <Button type="primary" loading={action.busy} onClick={prepare} disabled={!draft.name.trim() || !role || !changed ||
            !draft.scopes.length || !old && !draft.memberIds.length || invalid || stale || tooMany || !!unavailable || !!error}>预览组授权</Button>
          <Button disabled={action.busy} onClick={() => { edit(undefined); action.reset() }}>取消编辑</Button>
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
