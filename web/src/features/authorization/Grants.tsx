import { useState } from 'react'
import { Alert, Button, Checkbox, Select } from 'antd'
import type { Role, Scope } from '../../api/generated'
import { useDraft } from '../../patterns/useDraft'
import { useNavigation } from '../../patterns/Navigation'
import { memberName } from '../account/member'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { type Directory, DirectoryCheck, ErrorPanel, useChange, useDirectory, whole } from './shared'
import { GrantPeriod, type Period, covers, times } from './GrantPeriod'
import ScopePicker, { emptyScope } from './ScopePicker'
import { ScopeDetails } from './ScopeDetails'
import { scopeKey, wildcard } from './scopeLabels'
import { listOwner, scopeBasis, targetFor, useAssignment } from './accessObjects'
import GrantList, { type Criteria, selection } from './GrantList'
import { useGrantClock } from './useGrantClock'
import s from './access.module.css'

type Draft = Period & {
  member: string; role?: Pick<Role, 'id' | 'revision'>; scope: Scope; all: boolean; basis?: string; resource?: string
}
const initial: Draft = { member: '', scope: emptyScope, all: false, start: '', end: '' }

function start(data: Directory, criteria: Criteria): Draft {
  const role = data.roles.find(r => r.id === criteria.role)
  const fixed = targetFor(data.targets, criteria)
  return { ...initial, member: criteria.member, role: role && { id: role.id, revision: role.revision },
    resource: fixed && scopeBasis([fixed], fixed.scope) }
}

export default function Grants(props: Context) {
  const { data, error, canWrite, reload } = useDirectory(props, 'grants')
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  return <Records props={props} data={data} canWrite={canWrite} error={error} reload={reload} />
}

function Records({ props, data, canWrite, error, reload }: {
  props: Context; data: Directory; canWrite: boolean; error: string; reload: () => Promise<void>
}) {
  const { params } = useNavigation()
  const permitted = canWrite && props.account.permissions.includes('iam.members')
  const assignment = useAssignment(permitted ? data.state : undefined)
  const [context, focus] = useState(() => selection(params))
  const [draft, edit] = useState(() => start(data, context))
  const now = useGrantClock(data, props.account.member.id, draft.end ? Date.parse(draft.end) : 0, reload)
  const checking = data.state !== 'ready'
  const self = props.account.member.id
  const members = data.members.filter(m => m.enabled && m.id !== self)
  const fixed = targetFor(data.targets, context)
  const fixedResource = !!(context.module || context.target)
  const usable = data.roles.filter(r => r.builtin !== 'installation_root' && r.state === 'active' && r.permissions.length &&
    r.permissions.every(id => data.permissions.some(p => p.enabled && p.id === id)) &&
    (!fixedResource || fixed && r.permissions.some(id => id.startsWith(fixed.module + '.'))))
  const role = usable.find(r => r.id === draft.role?.id && r.revision === draft.role?.revision)
  const points = data.permissions.filter(p => role?.permissions.includes(p.id))
  const space = points.some(p => p.scope === 'space')
  const targets = data.targets.filter(t => points.some(p => p.id.startsWith(t.module + '.')))
  const scope = fixedResource ? fixed?.scope : draft.all ? whole : draft.scope
  const validScope = !!scope && (draft.all || !space && !wildcard(scope) && targets.some(t => scopeKey(t.scope) === scopeKey(scope)))
  const staleScope = fixedResource ? !fixed || draft.resource !== scopeBasis([fixed], fixed.scope)
    : !!draft.basis && (!scope || draft.basis !== scopeBasis(targets, scope))
  const { startsAt, endsAt, invalid } = times(draft)
  const covered = validScope && points.every(p => covers(data, self, p.id, scope, endsAt))
  const validMember = members.some(m => m.id === draft.member)
  const eligible = permitted && !checking && !!role && validMember && covered && !invalid && !staleScope
  const changed = draft.member !== context.member || draft.role?.id !== (context.role || undefined) ||
    !!(draft.start || draft.end || draft.all || Object.values(draft.scope).some(Boolean))
  const discard = useDraft(assignment.editing && permitted && changed)

  function close() {
    if (!assignment.editing) return
    edit(initial)
    assignment.close()
  }
  const action = useChange(props, data, reload, close, !canWrite || assignment.editing && !eligible)
  function cancel() {
    if (action.busy) return
    const leave = () => { action.reset(); close() }
    if (changed) discard(leave, '关闭后将丢失本次填写的授权内容。', '放弃分配')
    else leave()
  }
  function chooseRole(id: string) {
    const selected = usable.find(r => r.id === id)
    if (!selected) return
    edit({ ...draft, role: { id, revision: selected.revision }, all: false, scope: emptyScope, basis: undefined })
  }
  function preview() {
    if (!eligible || !role || !scope || action.busy) return
    void action.preview({ revision: data.revision, grant: {
      memberId: draft.member, roleId: role.id, roleRevision: role.revision, startsAt, endsAt, scopes: [scope],
    } }, '分配角色')
  }

  const unavailable = !permitted || !assignment.editing || params.has('binding') ||
    !!context.member && !members.some(m => m.id === context.member) ||
    !!context.role && !data.roles.some(r => r.id === context.role) ||
    !!context.group && !data.groups.some(g => g.id === context.group) || fixedResource && !fixed
  const owner = listOwner(props.account, canWrite)
  return <div className={s.stack}>
    <ErrorPanel error={error} reload={reload} />
    {!params.has('create') ? <GrantList key={owner} account={props.account} owner={owner} data={data} now={now}
      busy={action.busy} feedback={action.feedback}
      assign={permitted ? criteria => {
        action.reset()
        focus(criteria)
        edit(start(data, criteria))
        assignment.open(criteria)
      } : undefined}
      withdraw={canWrite ? b => {
        if (!checking && !action.busy) void action.preview({ revision: data.revision, withdraw: { id: b.id, revision: b.revision } }, '撤回授权')
      } : undefined} /> :
      unavailable && !checking ? <Alert type="warning" title="当前不可分配角色，请重新选择"
        action={<Button onClick={cancel}>返回授权记录</Button>} /> :
        <section aria-label="分配角色" className={s.stack} onKeyDown={e => {
          if (e.key !== 'Escape' || e.defaultPrevented || action.review || (e.target as HTMLElement).closest('.ant-select-open')) return
          e.preventDefault()
          e.stopPropagation()
          cancel()
        }}>
          <PageHeader title="分配角色" description="只分配已有角色。授权仅在确认影响后生效。" />
          {action.feedback}
          <Panel title="成员、角色与授权范围">
            <div className={s.stack}>
              <div className={s.fields}>
                <label className={s.label}>成员
                  <Select aria-label="成员" disabled={checking || !!context.member} placeholder="选择其他成员" showSearch={{ optionFilterProp: 'label' }}
                    value={validMember ? draft.member : undefined} onChange={member => edit({ ...draft, member })}
                    options={members.map(m => ({ value: m.id, label: memberName(m) }))} />
                </label>
                <label className={s.label}>角色
                  <Select aria-label="角色" disabled={checking} placeholder="选择已启用的角色" showSearch={{ optionFilterProp: 'label' }} value={role?.id}
                    onChange={chooseRole} options={usable.map(r => ({ value: r.id, label: r.name }))} />
                </label>
              </div>
              {!checking && draft.member && !validMember && <Alert type="warning" title="该成员不可用，请重新选择" />}
              {!checking && draft.role && !role && <Alert type="warning" title="角色已变化、停用或没有权限，请重新选择并核对范围" />}
              {role && <>
                <div className={s.summary}>{points.map(p => p.label).join('、')}</div>
                {fixedResource && fixed ? <ScopeDetails scope={fixed.scope} label={data.scopeLabels.text(fixed.scope, role.permissions)} /> :
                  <>
                    <Checkbox checked={draft.all} onChange={e => edit({ ...draft, all: e.target.checked, scope: emptyScope, basis: undefined })}>
                      授予全空间范围（包括未来资源）
                    </Checkbox>
                    {!draft.all && (space ? <Alert showIcon type="info" title="当前角色包含空间级权限，需明确确认全空间范围" />
                      : <ScopePicker value={draft.scope} targets={targets} change={scope => edit({ ...draft, scope,
                        basis: scope.object ? scopeBasis(targets, scope) : undefined })} />)}
                  </>}
                {staleScope && <Alert type="warning" title={fixedResource ? '原资源已变化，请返回列表重新选择' : '原资源已变化，请重新选择'} />}
                {fixedResource && space && <Alert type="warning" title="该角色包含空间级权限，不能仅授予当前资源。" />}
                {validScope && !covered && <Alert type="warning" title="本人委派上限无法覆盖全部权限、范围和期限，请调整后重试。" />}
              </>}
              <GrantPeriod value={draft} change={v => edit({ ...draft, ...v })} />
              <DirectoryCheck data={data} reload={reload} />
              <div className={s.controls}>
                <Button type="primary" loading={action.busy} disabled={!eligible} onClick={preview}>预览授权</Button>
                <Button disabled={action.busy} onClick={cancel}>取消分配</Button>
              </div>
            </div>
          </Panel>
        </section>}
    {action.review}
  </div>
}
