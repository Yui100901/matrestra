import type { Schedule, ScheduleWeek } from '../../api/generated'
import type { Filters } from '../../patterns/visits'

export type CalendarSelection = NonNullable<Filters['calendar']>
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

export function validDay(day: string) {
  return /^\d{4}-\d{2}-\d{2}$/.test(day) && day >= '1971-01-01' && day <= '9998-12-31' &&
    Number.isFinite(Date.parse(day)) && moveDate(day, 0) === day
}

export const zones = ['UTC', 'Asia/Shanghai', 'Asia/Tokyo', 'Asia/Singapore', 'Asia/Kolkata', 'Europe/London',
  'Europe/Paris', 'America/New_York', 'America/Los_Angeles', 'Australia/Sydney']

// Intl can accept numeric offsets and arbitrary casing which the server's IANA lookup cannot.
export function calendarZone(value: string) {
  if (!/^[A-Za-z]/.test(value) || value.length > 80) return
  try {
    const name = new Intl.DateTimeFormat('en', { timeZone: value }).resolvedOptions().timeZone
    return zones.includes(value) ? value : name
  } catch { return }
}

export const localZone = calendarZone(Intl.DateTimeFormat().resolvedOptions().timeZone) ?? 'UTC'

export function readCalendar(params: URLSearchParams, previous?: CalendarSelection) {
  // Only a menu visit without a query inherits workspace filters. A shared link
  // must never pick up the recipient's unrelated page or overlap selection.
  if (!params.size && previous) return { ...previous, invalid: false }
  let invalid = [...params.keys()].some(key => !['day', 'zone', 'page', 'conflicts', 'inactive'].includes(key))
  function read(key: string, parse: (v: string) => string | undefined, fallback: string) {
    const values = params.getAll(key)
    if (!values.length) return fallback
    const value = values.length === 1 && parse(values[0]!)
    if (value) return value
    invalid = true
    return fallback
  }
  const flag = (v: string) => v === '0' || v === '1' ? v : undefined
  const zone = read('zone', calendarZone, localZone)
  const day = read('day', v => validDay(v) ? v : undefined, dateIn(zone))
  const page = Number(read('page', v => /^[1-9]\d*$/.test(v) && Number.isSafeInteger(Number(v)) ? v : undefined, '1'))
  const conflicts = read('conflicts', flag, '0') === '1'
  const inactive = read('inactive', flag, '0') === '1'
  return { day, zone, page, conflicts, inactive, invalid }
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
