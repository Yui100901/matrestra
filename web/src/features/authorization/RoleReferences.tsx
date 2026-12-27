import type { Binding, Role } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import { memberName } from '../account/member'
import { duration } from './GrantPeriod'
import { ScopeList } from './ScopeDetails'
import type { Directory } from './shared'
import s from './access.module.css'

export default function RoleReferences({ data, role, references }: {
  data: Directory; role: Role; references: Binding[]
}) {
  const groups = data.groups.filter(g => g.roleId === role.id)
  const users = new Map(data.members.map(m => [m.id, memberName(m)]))
  const owners = new Map(groups.map(g => [g.id, g.name]))
  return <div className={s.stack}>
    <div className={s.controls}>
      <span>角色修订 {role.revision} · <CopyableID value={role.id} label="复制角色编号" /></span>
      <PageLink to="grants" params={{ role: role.id }} label="查看角色授权" />
    </div>
    <details>
      <summary>未撤回且未到期的授权 · {references.length} 条，关联授权组 · {groups.length} 个</summary>
      <p>修改权限或停用角色会影响引用此角色的授权，包含尚未开始的授权。提交前请核对影响。</p>
      {groups.map(g => <div key={g.id} className={s.line}>
        <strong className={s.grow}>{g.name} · {g.memberIds.length} 位成员 · {g.scopes.length} 个范围</strong>
        <PageLink to="grant-groups" params={{ group: g.id }} label="查看授权组" />
      </div>)}
      {references.map(b => <div key={b.id} className={s.line}>
        <div className={s.grow}>
          <strong>{users.get(b.memberId) ?? b.memberId}</strong>
          <div>{b.groupId ? '组授权 · ' + (owners.get(b.groupId) ?? b.groupId) : '直接授权'} · {duration(b.startsAt, b.endsAt)}</div>
          <ScopeList data={data} roleId={role.id} scopes={b.scopes} />
        </div>
      </div>)}
    </details>
  </div>
}
