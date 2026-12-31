import { useLayoutEffect } from 'react'

const storage = 'matrestra.audit.filters.v1'
const limits = [20, 50, 100]
export const sizeOptions = limits.map(value => ({ value, label: '每页 ' + value + ' 条' }))
export const initial = { category: 'people', query: '', subject: '', target: '', field: '', start: '', end: '', outcome: '', limit: 20 }
type Ordinary = typeof initial

// A reload starts a fresh query with the signed-in session's current scope.
// Never save results, pagination cursors or a business receipt.
export function restoredAudit(owner: string): { filter: Ordinary; expanded: boolean } | undefined {
  try {
    const nav = performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined
    if (!owner || nav?.type !== 'reload' || nav.name !== location.href) return
    const raw = sessionStorage.getItem(storage)
    if (!raw || raw.length > 4096) return
    const saved = JSON.parse(raw)
    if (saved.owner !== owner || !saved.filter) return
    const { category, query, subject = '', target = '', start, end, outcome, field, limit = initial.limit } = saved.filter
    if (!limits.includes(limit) || !['people', 'devices', 'system', ''].includes(category) || !['', 'action', 'target', 'subject', 'combined'].includes(field) ||
      !['', 'ok', 'denied', 'failed', 'unknown'].includes(outcome) ||
      ![query, subject, target].every(v => typeof v === 'string' && v.length <= 160 && !v.includes('\0')) ||
      (field !== 'combined' && (subject || target)) ||
      ![start, end].every(v => typeof v === 'string' && (!v || v.length <= 32 && Number.isFinite(Date.parse(v))))) return
    return { filter: { category, query, subject, target, start, end, field, outcome, limit }, expanded: saved.expanded === true }
  } catch { return }
}

export function useAuditRefresh(owner: string, filter: Ordinary, expanded: boolean) {
  useLayoutEffect(() => {
    try { sessionStorage.removeItem(storage) } catch { return }
    if (!owner || filter.field === 'cause' || Object.entries(initial).every(([key, value]) => filter[key as keyof Ordinary] === value)) return
    function onHide() {
      try { sessionStorage.setItem(storage, JSON.stringify({ owner, filter, expanded })) } catch { /* optional tab storage */ }
    }
    window.addEventListener('pagehide', onHide)
    return () => window.removeEventListener('pagehide', onHide)
  }, [owner, filter, expanded])
}
