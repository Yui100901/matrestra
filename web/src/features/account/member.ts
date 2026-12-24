import type { Member } from '../../api/generated'

export function memberName(m: Member) {
  return m.displayName + ' · ' + m.handle
}

export function matchesMember(m: Member, query: string) {
  const term = query.trim().toLowerCase()
  return memberName(m).toLowerCase().includes(term) || m.id.toLowerCase() === term
}
