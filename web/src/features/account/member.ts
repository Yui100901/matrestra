import type { Member } from '../../api/generated'

export function memberName(m: Member) {
  return m.displayName + ' · ' + m.handle
}

export function matchesMember(m: Member, query: string) {
  const term = query.trim().toLowerCase()
  return memberName(m).toLowerCase().includes(term) || m.id.toLowerCase() === term
}

// Match liveMember. A person with a temporary password can sign in to
// change it but does not yet have an executable set of permissions.
export function canInspect(member?: Member) {
  return !!member?.enabled && !member.passwordChangeRequired
}
