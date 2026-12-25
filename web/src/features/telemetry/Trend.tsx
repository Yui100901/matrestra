import { useEffect, useRef, useState } from 'react'
import { Button } from 'antd'
import type { Reading, ReadingComparison } from '../../api/generated'
import { time } from './common'
import s from '../../patterns/Fields.module.css'
import c from './Comparison.module.css'

const palette = ['#1778db', '#d7651d', '#00947b', '#9262d1', '#bd5086', '#428408', '#b88e00', '#1888a1']
export const color = (i: number) => palette[i % palette.length]!
export const stamp = (v: number) => time(v) + '.' + String(v % 1000).padStart(3, '0')
const points = (items: Reading[]) => items.filter(v => v.disposition === 'current' && v.quality === 'good' &&
  Number.isFinite(Number(v.valueJson))).reverse()

// Positions use actual sample time, never array indexes. The keyboard slider
// visits distinct timestamps without interpolating a missing device value.
export default function Trend({ data, cursor, move }: {
  data: ReadingComparison
  cursor: number | undefined
  move: (value: number | undefined) => void
}) {
  const svg = useRef<SVGSVGElement>(null)
  const [size, resize] = useState({ width: 640, height: 220 })
  const series = data.series.map(v => points(v.samples))
  const all = series.flat()
  const times = [...new Set(all.map(v => v.sampledAt))].sort((a, b) => a - b)
  const values = all.map(v => Number(v.valueJson))
  useEffect(() => {
    if (!svg.current) return
    const watcher = new ResizeObserver(entries => {
      const r = entries[0]?.contentRect
      if (r && r.width && r.height) resize({ width: r.width, height: r.height })
    })
    watcher.observe(svg.current)
    return () => watcher.disconnect()
  }, [!!all.length])
  const follow = cursor != null && <Button size="small" onClick={() => move(undefined)}>跟随最新采样</Button>
  if (!all.length) return <div className={s.note}>时段内暂无可信采样点。可展开原始读数查看仅存档的样本。{follow}</div>
  const lo = Math.min(...values), hi = Math.max(...values)
  const start = times[0]!, end = times.at(-1)!
  const missing = cursor != null && !times.includes(cursor)
  const current = missing || cursor == null ? end : cursor
  const { width, height } = size
  const x = (t: number) => start === end ? width / 2 : 8 + (t - start) / (end - start) * (width - 16)
  const scale = Math.max(Math.abs(lo), Math.abs(hi)) || 1
  const y = (v: Reading) => hi === lo ? height / 2 : 12 + (hi / scale - Number(v.valueJson) / scale) /
    (hi / scale - lo / scale) * (height - 24)
  return <figure className={c.figure}>
    <figcaption><strong>采样趋势</strong> · {lo}{data.unit} 至 {hi}{data.unit}</figcaption>
    <div className={c.time}>按各设备最近 60 个样本绘制。空心点表示现已过期。仅存档样本不连线，长时间未更新会断开。</div>
    <svg ref={svg} className={c.chart} viewBox={'0 0 ' + width + ' ' + height} role="img" aria-label="同单位采样趋势">
      {[0, 0.5, 1].map(v => <line key={v} x1={8} x2={width - 8} y1={12 + (height - 24) * v} y2={12 + (height - 24) * v} stroke="var(--line)" />)}
      <line x1={x(current)} x2={x(current)} y1={4} y2={height - 4} stroke="currentColor" strokeDasharray="3 4" opacity={0.55} />
      {series.map((rows, i) => <g key={i} stroke={color(i)}>
        {rows.map((v, j) => {
          const previous = rows[j - 1]
          return <g key={v.id}>
            {previous && previous.freshUntil >= v.sampledAt && <line x1={x(previous.sampledAt)} y1={y(previous)}
              x2={x(v.sampledAt)} y2={y(v)} strokeWidth={2} strokeDasharray={i % 2 ? '5 3' : undefined} />}
            <circle cx={x(v.sampledAt)} cy={y(v)} r={current === v.sampledAt ? 5 : 3} strokeWidth={2}
              fill={v.stale ? 'var(--subtle)' : color(i)} onClick={() => move(v.sampledAt)}>
              <title>{data.series[i]?.name} · {stamp(v.sampledAt)} · {v.valueJson}{data.unit}</title>
            </circle>
          </g>
        })}
      </g>)}
    </svg>
    <div className={c.axis}><span>{stamp(start)}</span>{end !== start && <span>{stamp(end)}</span>}</div>
    {times.length > 1 && <input type="range" className={c.range} aria-label="核对采样时刻" min={0} max={times.length - 1}
      value={times.indexOf(current)} aria-valuetext={stamp(current)} onChange={e => move(times[Number(e.target.value)])} />}
    {missing && <div className={s.note}>原选时刻已移出本次采样范围，图中显示最新时刻。</div>}
    <div className={s.actions}>
      <span className={c.time}>{cursor == null || missing ? '最新时刻' : '选中时刻'} {stamp(current)}，仅显示该毫秒的实际采样，不用相邻时刻补值。</span>
      {follow}
    </div>
    <div className={s.actions}>
      {series.map((rows, i) => {
        const sample = rows.find(v => v.sampledAt === current)
        const actual = data.series[i]?.samples.find(v => v.sampledAt === current)
        const status = sample ? sample.valueJson + data.unit + (sample.stale ? '（已过期）' : '') :
          !actual ? '此刻无采样' : actual.quality !== 'good' ? '此刻质量未达标' : '此刻仅有存档样本'
        return <span className={c.legend} key={i}>
          <i className={c.dot} style={{ background: color(i) }} />
          <span>{i + 1} · {data.series[i]?.name}　{status}</span>
        </span>
      })}
    </div>
  </figure>
}
