import { Alert, Button, Input, Select } from 'antd'
import { Panel } from '../../ui'
import { memberName } from '../account/member'
import { pointName, type Directory } from './shared'
import ScopePicker, { emptyScope } from './ScopePicker'
import { ScopeDetails } from './ScopeDetails'
import { GrantPeriod, duration } from './GrantPeriod'
import type { groupEligibility } from './groupEligibility'
import { hasScope, type GroupDraft, type validateGroup } from './groupDraft'
import { scopeKey, scopeName } from './scopeLabels'
import DevicePicker from './DevicePicker'
import s from './access.module.css'

type Props = {
  data: Directory
  eligibility: ReturnType<typeof groupEligibility>
  selection: ReturnType<typeof validateGroup>
  draft: GroupDraft
  directory: boolean
  busy: boolean
  invalid: boolean
  canCreate: boolean
  edit: (v: GroupDraft) => void
  prepare: () => void
  create: () => void
  cancel: () => void
}

export default function GrantGroupEditor({ data, eligibility, selection, draft, directory, busy, invalid, canCreate,
  edit, prepare, create, cancel }: Props) {
  const { original: old, deviceFirst } = draft
  const { role, members, stale, staleMembers, match, choices, tooMany, unavailable, changedTargets, expands } = selection
  const { device, basis } = eligibility
  const blocked = invalid || data.state !== 'ready'
  // A role-first draft starts blank. The device-first path must first
  // revalidate the chosen device and its available permissions.
  const blockDraft = invalid || data.state === 'failed' || deviceFirst && (blocked || !eligibility.permissions.length)
  const changedScope = !!role && !!draft.pending && draft.pending !== basis(draft.scope, role.permissions)
  const options = eligibility.roles.filter(v => !deviceFirst || device && v.choices.length)
  function switchMode(first: boolean) {
    if (deviceFirst !== first) edit({ ...draft, deviceFirst: first, device: undefined, permissionQuery: '',
      role: undefined, scopes: [], scope: emptyScope, pending: undefined, basis: {} })
  }
  const controls = <div className={s.controls}>
    <Button type="primary" loading={busy} onClick={prepare} disabled={blocked || selection.blocked}>预览组授权</Button>
    <Button disabled={busy} onClick={cancel}>取消编辑</Button>
  </div>
  if (old && data.state !== 'ready') return <Panel title="编辑授权组">
    <div className={s.stack} inert={busy}>
      {controls}
      <span role="status">{data.state === 'checking' ? '正在核对权限目录，完成后可编辑成员和范围。' : '权限目录读取失败，请重试或取消编辑。'}</span>
    </div>
  </Panel>
  const names = new Map(members.map(m => [m.id, memberName(m)]))
  return <Panel title={old ? '编辑授权组' : '新建授权组'}>
    <div className={s.stack} inert={busy}>
      {old && controls}
      {old ? <div className={s.summary}>{old.name} · {role?.name} v{old.roleRevision} · {duration(old.startsAt, old.endsAt)}
        <div>本次仅调整成员和范围。更换范围会重新生成组内绑定，直接授权不受影响。</div></div> :
        <label className={s.label}>组名称<Input autoFocus aria-label="组名称" maxLength={64} value={draft.name}
          onChange={e => edit({ ...draft, name: e.target.value })} /></label>}
      {!old && <>
        <GrantPeriod value={draft} change={v => edit({ ...draft, ...v })} />
        <div role="group" aria-label="选择授权路径" className={s.controls}>
          <Button type={deviceFirst ? 'default' : 'primary'} aria-pressed={!deviceFirst} onClick={() => switchMode(false)}>先选角色</Button>
          <Button type={deviceFirst ? 'primary' : 'default'} aria-pressed={deviceFirst} onClick={() => switchMode(true)}>先选设备</Button>
          <span className={s.muted}>切换路径会清除已选角色和范围。</span>
        </div>
        {deviceFirst && data.state === 'ready' && <DevicePicker eligibility={eligibility} stale={!!draft.device && !device}
          query={draft.permissionQuery} search={permissionQuery => edit({ ...draft, permissionQuery })}
          choose={device => edit({ ...draft, device, role: undefined, scopes: device ? [device.scope] : [], scope: emptyScope, pending: undefined, basis: {} })} />}
        {(!deviceFirst || device) && <>
          <label className={s.label}>资源角色
            <Select aria-label="资源角色" showSearch={{ optionFilterProp: 'label' }}
              disabled={!options.length} placeholder={options.length ? '选择角色' : '暂无适用的资源角色'}
              value={options.some(v => v.role.id === role?.id) ? role?.id : undefined}
              options={options.map(v => ({ label: v.role.name, value: v.role.id }))}
              onChange={id => {
                const chosen = options.find(v => v.role.id === id)?.role
                if (chosen) edit({ ...draft, role: { id, revision: chosen.revision }, scopes: device ? [device.scope] : [], scope: emptyScope, pending: undefined, basis: {} })
              }} />
          </label>
          {device && !options.length && <span>没有能覆盖此设备和有效期的已有角色。</span>}
          <div className={s.controls}>
            {canCreate ? <Button disabled={blockDraft} onClick={create}>创建资源角色并返回</Button> :
              <span>请联系管理员创建资源角色并分配对应的委派上限。</span>}
            {stale && busy && <span>正在重新核对角色和成员</span>}
          </div>
        </>}
      </>}
      {role && <div>角色 v{role.revision} · {role.permissions.map(id => pointName(data, id)).join('、')}</div>}
      {/* Redacting a member name can wrap its tag. Keep these tags below
          the role controls so a directory check cannot move a pressed button. */}
      <label className={s.label}>组成员 · 最多 100 人
        {directory ? <Select mode="multiple" aria-label="组成员" maxCount={100} showSearch={{ optionFilterProp: 'label' }}
          value={draft.memberIds} options={members.map(m => ({ label: memberName(m), value: m.id }))}
          labelRender={({ value }) => names.get(String(value)) ?? String(value)}
          onChange={memberIds => edit({ ...draft, memberIds })} placeholder="可选多名成员" /> :
          <Select mode="tags" aria-label="组成员编号" maxCount={100} value={draft.memberIds}
            tokenSeparators={[' ', ',', '，', '\n']} placeholder="输入本空间成员编号，按回车添加"
            onChange={ids => edit({ ...draft, memberIds: [...new Set(ids.map(id => id.trim()).filter(Boolean))] })} />}
      </label>
      {staleMembers && data.state === 'ready' && <Alert type="warning" title="有成员已停用或不再可选，请移除或重新选择成员。" />}
      {old && !draft.memberIds.length && <Alert showIcon type="warning" title="提交将撤回该组所有成员的组授权。" />}
      {role && !deviceFirst && <>
        <strong>资源范围 · 已选 {draft.scopes.length} / 100</strong>
        {draft.scopes.map(sc => <div key={scopeKey(sc)} className={s.bar}>
          <div className={s.grow}><ScopeDetails scope={sc}
            label={changedTargets.has(scopeKey(sc)) ? scopeName(sc) : data.scopeLabels.text(sc, role.permissions)} /></div>
          <Button onClick={() => edit({ ...draft, scopes: draft.scopes.filter(v => v !== sc) })}>移除范围</Button>
        </div>)}
        {changedTargets.size > 0 && expands && data.state === 'ready' &&
          <Alert type="warning" title="已选资源的来源或修订已变化，请移除后重新选择。" />}
        {choices.length ? <>
          <div className={s.muted}>{match?.summary}</div>
          <ScopePicker value={draft.scope} targets={choices} change={scope => edit({ ...draft, scope, pending: basis(scope, role.permissions) })} />
          {changedScope && <Alert type="warning" title="待添加的资源已变化，请重新选择。" />}
          <div><Button disabled={changedScope || !draft.pending || draft.scopes.length >= 100 || hasScope(draft.scopes, draft.scope) ||
            !choices.some(t => scopeKey(t.scope) === scopeKey(draft.scope))}
            onClick={() => draft.pending && edit({ ...draft, scopes: [...draft.scopes, draft.scope], scope: emptyScope, pending: undefined,
              basis: { ...draft.basis, [scopeKey(draft.scope)]: draft.pending } })}>添加范围</Button></div>
        </> : <Alert type="info" title={match?.summary ?? '角色已停用或不再适用，不能扩大组授权。'} />}
      </>}
      {tooMany && <Alert type="warning" title="成员数与范围数的乘积不能超过 1,000。" />}
      {unavailable && data.state === 'ready' && <Alert type="warning" title="请核对角色状态、委派范围和有效期。扩大授权时也会复核原创建者资格。" />}
      {stale && !busy && !blocked && <Alert type="warning" title={old ? '组或角色修订已变化，请取消后重新核对。' : '角色修订已变化或不可用，请重新选择角色和范围。'} />}
      {!old && data.state === 'checking' && <span role="status">正在核对权限目录，完成后可继续预览。</span>}
      {!old && controls}
    </div>
  </Panel>
}
