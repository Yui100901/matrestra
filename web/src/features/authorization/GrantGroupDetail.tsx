import type { Ref } from 'react'
import { Button } from 'antd'
import type { GrantGroup } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import { Panel, Status } from '../../ui'
import { canInspect, memberName } from '../account/member'
import { duration } from './GrantPeriod'
import { ScopeList } from './ScopeDetails'
import { pointName, roleName, statusName, type Directory } from './shared'
import s from './access.module.css'

export function groupState(group: GrantGroup, now: number) {
  if (group.endsAt && group.endsAt <= now) return '已过期'
  if (!group.memberIds.length) return '无成员'
  return group.startsAt > now ? '待生效' : '有效期内'
}

export default function GrantGroupDetail({ data, group, now, editButton, edit, disabled }: {
  data: Directory; group: GrantGroup; now: number; editButton: Ref<HTMLButtonElement>; edit: () => void; disabled: boolean
}) {
  const role = data.roles.find(r => r.id === group.roleId)
  const members = new Map(data.members.map(m => [m.id, m]))
  const name = (id: string) => {
    const person = members.get(id)
    return person ? memberName(person) : id
  }
  return <Panel title={group.name}>
    <div className={s.stack} role="group" aria-label={group.name}>
      <div className={s.bar}>
        <Status>{groupState(group, now)}</Status>
        <span>修订 {group.revision} · <CopyableID value={group.id} label="复制授权组编号" /></span>
      </div>
      {/* The owner's name becomes an ID during checks and can wrap differently. */}
      <div className={s.controls}>
        <Button ref={editButton} disabled={disabled || !role} onClick={edit}>编辑授权组</Button>
        <PageLink to="grants" params={{ group: group.id }} label="查看组授权" />
        <PageLink to="audit" params={{ target: group.id }} label="组审计" />
      </div>
      <div>归属人 {name(group.ownerId)} · {duration(group.startsAt, group.endsAt)}</div>
      <div className={s.bar}>
        <strong>{roleName(data, group.roleId)} v{group.roleRevision} · {role ? statusName[role.state] : '角色不可用'}</strong>
        {role && <PageLink to="roles" params={{ role: role.id }} label="查看角色" />}
      </div>
      {role && <div>{role.permissions.map(p => pointName(data, p)).join('、') || '当前角色没有权限'}</div>}
      <div>{group.memberIds.length} 位成员 · {group.scopes.length} 个范围。修改范围会重新生成组内绑定，不影响直接授权。</div>
      <details>
        <summary>核对成员和范围</summary>
        {group.memberIds.map(id => <div key={id} className={s.line}>
          <span className={s.grow}>{name(id)}</span>
          {canInspect(members.get(id)) && <PageLink to="effective" params={{ member: id }} label="试算此成员" />}
        </div>)}
        <ScopeList data={data} roleId={group.roleId} scopes={group.scopes} />
      </details>
    </div>
  </Panel>
}
