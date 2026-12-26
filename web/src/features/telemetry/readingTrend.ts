import type { Reading } from '../../api/generated'

export const numeric = (v: Reading) => /^\s*-?\d/.test(v.valueJson) && Number.isFinite(Number(v.valueJson))
export const trusted = (v: Reading) => v.disposition === 'current' && v.quality === 'good' && numeric(v)
export const byTime = (a: Reading, b: Reading) => a.sampledAt - b.sampledAt || a.cursor - b.cursor

// Samples are sorted oldest first. An archived backfill cannot displace a
// device report, and a quality failure invalidates earlier references.
export function atTime(samples: Reading[], at: number, unit: string) {
  const current = samples.findLast(v => v.sampledAt === at && (v.disposition === 'current' || v.reason === 'quality'))
    ?? samples.findLast(v => v.sampledAt === at)
  if (current) {
    if (current.quality !== 'good') return '此刻质量未达标'
    if (!trusted(current)) return '此刻仅有存档样本'
    return current.valueJson + unit + (current.stale ? '（已过期）' : '')
  }
  const prior = samples.findLast(v => v.sampledAt < at && (v.disposition === 'current' || v.reason === 'quality'))
  if (!prior || !trusted(prior) || prior.freshUntil <= at) return '此刻无采样'
  const ms = at - prior.sampledAt
  const elapsed = ms < 1000 ? ms + ' 毫秒' : ms / 1000 + ' 秒'
  return '此刻无采样 · 参考 ' + elapsed + '前 ' + prior.valueJson + unit + (prior.stale ? '（现已过期）' : '')
}

function tick(value: number, precision: number) {
  const magnitude = Math.abs(value)
  return magnitude >= 1e8 || (magnitude > 0 && magnitude < .001)
    ? value.toExponential(precision - 3)
    : String(+value.toPrecision(precision))
}

// Keep constant series visible and avoid overflow when endpoints have opposite signs.
export function valueAxis(values: number[]) {
  const low = Math.min(...values), high = Math.max(...values)
  const margin = low === high ? Math.max(1, Math.abs(low) * .05) : 0
  const min = Math.max(-Number.MAX_VALUE, low - margin)
  const max = Math.min(Number.MAX_VALUE, high + margin)
  const scale = Number.isFinite(max - min) ? 1 : 2
  const range = max / scale - min / scale
  const ratio = (value: number) => (max / scale - value / scale) / range
  const axis = [max, min / 2 + max / 2, min]
  // Use enough digits to distinguish small changes without crowding out the plot.
  for (let precision = 5; precision <= 11; precision++) {
    const ticks = axis.map(v => tick(v, precision))
    if (new Set(ticks).size === 3 && ticks.every(v => v.length <= 11)) {
      return { low, high, ticks, ratio, offset: undefined }
    }
  }
  // Very close values may not have a representable midpoint in absolute units.
  const span = max - min
  const ticks = [tick(span, 5), span / 2 ? tick(span / 2, 5) : '', '0']
  return { low, high, ticks, ratio, offset: min }
}
