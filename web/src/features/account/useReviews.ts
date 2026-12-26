import type { ReviewQuery } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { available, reviews, type ReviewSource } from './taskSources'
import type { Context } from './Workspace'

function useReviewSource({ client, account }: Context, source: ReviewSource, input: ReviewQuery, selected: string) {
  const allowed = available(account, source)
  const enabled = allowed && (!selected || source.id === selected)
  const result = useQuery(client, source.query, input, enabled)
  return { source, allowed, enabled, ...result }
}

// Hooks stay in a fixed order across package, permission and filter changes.
// Only a source with all relevant permissions issues a request.
export function useReviews(props: Context, selected = '', cursor?: { before: number; id: string }) {
  const input = { before: cursor?.before ?? 0, id: cursor?.id ?? '', summaryOnly: !cursor }
  const requests = [
    useReviewSource(props, reviews[0], input, selected),
    useReviewSource(props, reviews[1], input, selected),
    useReviewSource(props, reviews[2], input, selected),
    useReviewSource(props, reviews[3], input, selected),
    useReviewSource(props, reviews[4], input, selected),
  ]
  const enabled = requests.filter(v => v.enabled)
  const loading = enabled.some(v => !v.data && !v.error)
  const problems = enabled.filter(v => v.error)
  const total = enabled.reduce((sum, v) => sum + (v.data?.total ?? 0), 0)
  const reload = () => enabled.forEach(v => v.reload())
  return { requests, enabled, loading, problems, total, reload }
}
