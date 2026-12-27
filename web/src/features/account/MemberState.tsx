import type { Member } from '../../api/generated'
import { Status } from '../../ui'

export default function MemberState({ member }: { member: Member }) {
  if (!member.enabled) return <Status tone="danger">已禁用</Status>
  if (member.passwordChangeRequired) return <Status tone="warning">待改密</Status>
  return <Status tone="success">已启用</Status>
}
