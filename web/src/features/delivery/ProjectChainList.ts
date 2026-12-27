import type { GraphSummary } from '../../api/generated'

export type ChainFilter = { search: string; state: string; order: string }
export const initialFilter: ChainFilter = { search: '', state: '', order: '' }

export function chainList(items: GraphSummary[], { search, state, order }: ChainFilter) {
  const needle = search.trim().toLowerCase()
  const selected = items.filter(v => {
    if (needle && ![v.id, v.name, v.recent?.id].some(value => value?.toLowerCase().includes(needle))) return false
    switch (state) {
      case 'draft': return !v.latest
      case 'unpublished': return !!v.latest && v.publishedRevision !== v.revision
      case 'published': return !!v.latest
      case 'unused': return !v.recent
      case 'running': return ['running', 'waiting', 'pending'].includes(v.recent?.status ?? '')
      case 'failed': return ['failed', 'partial', 'review', 'timeout'].includes(v.recent?.status ?? '')
      case 'success': return v.recent?.status === 'success'
      default: return true
    }
  })
  if (order === 'recent') selected.sort((a, b) => (b.recent?.startedAt ?? 0) - (a.recent?.startedAt ?? 0))
  if (order === 'name') selected.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN', { numeric: true }))
  return selected
}
