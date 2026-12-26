import type { AvailablePermission, Limit } from '../../api/generated.ts'

export const states = ['有效', '待生效', '已撤回', '已过期', '模块停用', '版本不符', '成员禁用'] as const

export function limitStatus(l: Limit, p: AvailablePermission | undefined, enabled: boolean | undefined, now: number) {
  if (l.revoked) return '已撤回'
  if (l.endsAt && l.endsAt <= now) return '已过期'
  if (!p || l.version !== p.version) return '版本不符'
  if (!p.enabled) return '模块停用'
  if (enabled === false) return '成员禁用'
  if (l.startsAt > now) return '待生效'
  return '有效'
}

// A disabled or superseded version never becomes valid just by waiting.
// Use one timer for all visible records, including those on other pages.
export function nextChange(limits: Limit[], now: number, draftEnd: number) {
  let next = draftEnd > now ? draftEnd : Infinity
  for (const l of limits) {
    if (l.revoked) continue
    if (l.startsAt > now) next = Math.min(next, l.startsAt)
    if (l.endsAt > now) next = Math.min(next, l.endsAt)
  }
  return next
}
