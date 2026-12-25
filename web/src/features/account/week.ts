import type { Schedule, ScheduleWeek } from '../../api/generated'

export type Source = 'services' | 'engine' | 'ops'
export type Series = { source: Source; page: ScheduleWeek }
export type Occurrence = {
  source: Source; plan: Schedule; at: number; conflict?: string
}

// Count occurrences, not pairs. A single maintenance window covered by
// several schedules still contributes one row to a given day.
export function visibleDay(items: Occurrence[], conflicts: boolean) {
  const overlaps = items.filter(row => !!row.conflict)
  return { total: items.length, overlap: overlaps.length, rows: conflicts ? overlaps : items }
}

export function moveDate(day: string, offset: number) {
  const d = new Date(day + 'T00:00:00Z')
  d.setUTCDate(d.getUTCDate() + offset)
  return d.toISOString().slice(0, 10)
}

export function dateIn(zone: string, stamp = Date.now()) {
  const parts = new Intl.DateTimeFormat('en', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(stamp)
  return ['year', 'month', 'day'].map(key => parts.find(v => v.type === key)?.value).join('-')
}

// Merge intervals for each explicit resource separately. Only two equal
// points coincide. Windows are half-open, so one ending at 02:05 permits
// a 02:05 start. Names, addresses and unrelated graph entries are ignored.
function overlaps(rows: Occurrence[]) {
  const last = new Map<string, Occurrence>()
  for (const item of rows) {
    if (!item.plan.enabled) continue
    for (const id of item.plan.targets) {
      const prior = last.get(id)
      if (prior && prior !== item && (prior.at === item.at || prior.plan.end > item.at)) {
        prior.conflict ??= id
        item.conflict ??= id
      }
      if (!prior || prior.plan.end <= item.at || prior.plan.end < item.plan.end) last.set(id, item)
    }
  }
}

export function calendarDays(series: Series[], includeDisabled: boolean) {
  const bounds = series[0]?.page.days ?? []
  const days = bounds.slice(0, 7).map(() => [] as Occurrence[])
  for (const { source, page } of series) {
    for (const plan of page.items) {
      if (!includeDisabled && !plan.enabled) continue
      for (const at of plan.starts) {
        for (const [index, list] of days.entries()) {
          const begin = bounds[index]!, end = bounds[index + 1]!
          if (begin < end && at < end && (plan.end ? plan.end > begin : at >= begin)) list.push({ source, plan, at })
        }
      }
    }
  }
  for (const rows of days) {
    rows.sort((a, b) => a.at - b.at || a.plan.id.localeCompare(b.plan.id))
    overlaps(rows)
  }
  return days
}
