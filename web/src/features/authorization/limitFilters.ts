import { useLayoutEffect } from 'react'
import type { Filters } from '../../patterns/visits'
import { defaultRecordSize } from './RecordPages'
import { states } from './limitStatus'

export type Criteria = NonNullable<Filters['delegation']>
export const empty: Criteria = { member: '', permission: '', source: '', status: '' }
const storage = 'matrestra.delegation.filters.v1'

// Save just before leaving the document. Another tab opened from this one
// cannot inherit a live search from the sessionStorage copy at window.open.
export function savedFilters(owner: string): Filters | undefined {
  try {
    const nav = performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined
    if (!owner || nav?.type !== 'reload' || nav.name !== location.href) return
    const raw = sessionStorage.getItem(storage)
    if (!raw || raw.length > 4096) return
    const { filter, keyword, delegation, offset, recordSize } = JSON.parse(raw)
    if (filter !== owner || typeof keyword !== 'string' || keyword.length > 256 ||
      !Number.isSafeInteger(offset) || offset < 1 || (recordSize !== undefined && ![5, 10, 20].includes(recordSize)) || !delegation) return
    const { member, permission, source, status } = delegation
    if (![member, permission, source, status].every(v => typeof v === 'string' && v.length <= 256) ||
      !['', '手工', '自动'].includes(source) || !['', ...states].includes(status)) return
    return { filter, keyword, delegation: { member, permission, source, status }, offset, recordSize: recordSize ?? 20 }
  } catch { return }
}

export function useRefreshFilters(filters?: Filters) {
  useLayoutEffect(() => {
    try { sessionStorage.removeItem(storage) } catch { return }
    if (!filters?.filter || !filters.keyword && filters.offset === 1 && filters.recordSize === defaultRecordSize() &&
      !Object.values(filters.delegation ?? {}).some(Boolean)) return
    const persist = () => {
      try { sessionStorage.setItem(storage, JSON.stringify(filters)) } catch { /* tab storage is optional */ }
    }
    window.addEventListener('pagehide', persist)
    return () => window.removeEventListener('pagehide', persist)
  }, [filters])
}
