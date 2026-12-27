import type { AvailablePermission } from '../../api/generated'
import { businessWords } from '../../patterns/businessWords'
import { matchesSearch } from '../../patterns/search'
import { describe } from '../account/moduleGuide'

// An exact ID must not also select longer siblings such as catalog.docs_edit.
// Put direct matches ahead of matches that need the public module description.
export function searchPermissions(points: AvailablePermission[], query: string) {
  const term = query.trim().toLowerCase()
  if (!term) return points
  const exact = points.find(p => p.id === term)
  if (exact) return [exact]
  const direct: AvailablePermission[] = []
  const related: AvailablePermission[] = []
  for (const p of points) {
    if (matchesSearch(term, p.id, p.label)) direct.push(p)
    else {
      const guide = describe(p.id.split('.')[0]!)
      if (matchesSearch(term, p.id, p.label, guide.title, guide.purpose, ...businessWords(p.id))) related.push(p)
    }
  }
  return [...direct, ...related]
}
