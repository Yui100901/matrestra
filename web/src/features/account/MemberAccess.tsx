import { useCallback, useState } from 'react'
import { Alert, Button } from 'antd'
import type { Member } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel, Status } from '../../ui'
import { Decisions } from '../authorization/Capabilities'
import { bindingStatus } from '../authorization/bindingStatus'
import { deadline } from '../authorization/shared'
import { useGrantClock } from '../authorization/useGrantClock'
import { canInspect } from './member'
import type { Context } from './Workspace'
import s from './account.module.css'

export default function MemberAccess({ account, client, generation, reconnect, accessCheck, member }: Context & { member: Member }) {
  const { memory } = useNavigation()
  const [tick, change] = useState(0)
  const refresh = useCallback(() => change(n => n + 1), [])
  const scope = [account.viewKey, account.revision, generation, reconnect, accessCheck, member.id, member.revision, tick].join('/')
  const manage = account.permissions.includes('iam.bindings')
  const records = manage || account.permissions.includes('iam.grants_read')
  const effective = manage || account.permissions.includes('iam.effective_read')
  const history = useQuery(client, manage ? 'authorization' : 'authorizationView',
    manage ? undefined : { page: 'grants' }, records, scope)
  const capabilities = useQuery(client, 'effectivePermissions', { memberId: member.id }, canInspect(member) && effective, scope)
  const result = capabilities.data?.find(v => v.memberId === member.id)
  const directory = history.data
  const roles = new Map(directory?.roles.map(r => [r.id, r]))
  const bindings = (directory?.bindings ?? []).filter(b => b.memberId === member.id)
    .sort((a, b) => Number(a.revoked) - Number(b.revoked) || b.startsAt - a.startsAt || a.id.localeCompare(b.id))
  let end = 0
  for (const object of result?.objects ?? []) for (const source of object.sources) {
    if (source.endsAt && (!end || source.endsAt < end)) end = source.endsAt
  }
  const now = useGrantClock(directory, member.id, end, refresh)
  const ready = (!records || !!directory || !!history.error) &&
    (!canInspect(member) || !effective || !!capabilities.data || !!capabilities.error)
  // Register this detail visit too. Its role rows have their own return focus.
  useListPosition(memory, ready, { keyword: '' })
  return <>
    {effective && <Panel title="有效权限" extra={<Button onClick={refresh}>重新核对</Button>}>
      {!member.enabled ? <Alert type="info" title="成员已禁用，当前不能使用授权" /> :
        member.passwordChangeRequired ? <span>当前仅可登录并修改临时密码。</span> :
        capabilities.error ? <Alert type="warning" title="暂时无法试算，请核对账号状态和权限" /> :
          !result ? <LoadState state="loading" /> :
            <div className={s.stack}>
              <div>空间权限 {result.permissions.length} 项 · 可见资源 {result.objects.length} 项</div>
              <details><summary>展开权限与来源</summary><Decisions result={result} /></details>
            </div>}
    </Panel>}
    {records && <Panel title="角色与授权" extra={<PageLink to="grants" params={{ member: member.id }} label="全部授权记录" />}>
      {history.error ? <LoadState state="error" retry={refresh} /> : !directory ? <LoadState state="loading" /> :
        !bindings.length ? <Alert type="info" title="暂无授权记录" /> : <>
          <div className={s.muted}>每条记录对应一次角色分配。可用权限还受模块状态、资源范围和审批条件限制。</div>
          {bindings.map(b => {
            const role = roles.get(b.roleId)
            const state = bindingStatus(b, role, member.enabled, now)
            return <div className={s.item} key={b.id} data-list-row={b.id} role="group" aria-label={role?.name ?? b.roleId}>
              <div><strong>{role?.name ?? b.roleId}</strong>
                <div className={s.muted}>{b.groupId ? '组授权' : '直接授权'} · {b.scopes.length} 个范围</div>
                <div className={s.muted}>{deadline(b.startsAt)} 至 {deadline(b.endsAt)}</div>
              </div>
              <Status tone={state === '授权中' ? 'success' : 'neutral'}>{state}</Status>
              <div className={s.memberLinks}>
                {role && <PageLink to="roles" params={{ role: role.id }} label="查看角色" />}
                <PageLink to="grants" params={{ binding: b.id }} label="查看范围" />
              </div>
            </div>
          })}
        </>}
    </Panel>}
    {!records && !effective && <Alert type="info" title="当前权限仅可维护成员资料，无法查看角色与有效权限" />}
  </>
}
