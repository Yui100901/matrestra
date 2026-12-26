import { useEffect, useRef, useState } from 'react'
import { Button } from 'antd'
import type { Reading, ReadingSeries } from '../../api/generated'
import { atTime, byTime, trusted, valueAxis } from './readingTrend'
import { time } from './common'
import s from '../../patterns/Fields.module.css'
import c from './Comparison.module.css'

const palette = ['#1778db', '#d7651d', '#00947b', '#9262d1', '#bd5086', '#428408', '#b88e00', '#1888a1']
export const color = (i: number) => palette[i % palette.length]!
export const stamp = (v: number) => time(v) + '.' + String(v % 1000).padStart(3, '0')
type Series = Pick<ReadingSeries, 'name' | 'nodeId' | 'samples'>

// The cursor visits actual timestamps, even while inspecting a single line.
export default function Trend({ data, cursor, move, focus, isolate }: {
  data: { series: Series[]; unit: string }
  cursor: number | undefined
  move: (value: number | undefined) => void
  focus?: string
  isolate?: (id: string | undefined) => void
}) {
  const svg = useRef<SVGSVGElement>(null)
  const [size, resize] = useState({ width: 640, height: 220 })
  const [hover, point] = useState<{ name: string; sample: Reading }>()
  const samples = data.series.map(v => [...v.samples].sort(byTime))
  const series = samples.map(rows => rows.filter(trusted))
  const all = series.flat()
  const times = [...new Set(all.map(v => v.sampledAt))].sort((a, b) => a - b)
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
  if (!all.length) return <div className={s.note}>暂无可信数值采样点。可在原始读数中查看仅存档的样本。{follow}</div>
  const { low, high, ticks, ratio, offset } = valueAxis(all.map(v => Number(v.valueJson)))
  const start = times[0]!, end = times.at(-1)!
  const missing = cursor != null && !times.includes(cursor)
  const current = missing || cursor == null ? end : cursor
  const { width, height } = size
  const left = Math.max(...ticks.map(v => v.length)) * 8 + 16, right = width - 10
  const x = (t: number) => start === end ? (right + left) / 2 : left + (t - start) / (end - start) * (right - left)
  const y = (v: Reading) => 14 + ratio(Number(v.valueJson)) * (height - 28)
  const multi = data.series.length > 1
  const solo = data.series.find((v, i) => v.nodeId === focus && !!series[i]?.length)
  return <figure className={c.figure}>
    <figcaption>
      <strong>采样趋势</strong> · {low}{data.unit}{low !== high && ' 至 ' + high + data.unit}
      {offset != null && <> · 纵轴显示相对 {offset}{data.unit} 的变化量</>}
    </figcaption>
    <div className={c.time}>{multi ? '每台最近 60 个样本。点击图例可单独查看，再次点击恢复全部。' : '仅绘制本页同一属性与能力版本的样本。'}
      空心点表示现已过期。仅存档样本不连线，长时间未更新会断开。</div>
    {multi && <div className={c.legendBar} role="group" aria-label="曲线图例">
      {data.series.map(({ name, nodeId }, i) => <button type="button" key={nodeId} aria-pressed={solo?.nodeId === nodeId}
        disabled={!series[i]?.length} onClick={() => { point(undefined); isolate?.(solo?.nodeId === nodeId ? undefined : nodeId) }}>
        <i className={c.dot} style={{ background: color(i) }} />{i + 1} · {name}
      </button>)}
    </div>}
    <div className={c.plot}>
      <svg ref={svg} className={c.chart} viewBox={'0 0 ' + width + ' ' + height} role="img"
        aria-label={multi ? '同单位采样趋势' : '单台采样趋势'} onPointerLeave={() => point(undefined)}>
        {ticks.map((value, i) => {
          const top = 14 + (height - 28) * i / 2
          return <g key={i}>
            <text x={left - 10} y={top + 4} textAnchor="end" fontSize="12" fill="var(--muted)">{value}</text>
            <line x1={left} x2={right} y1={top} y2={top} stroke="var(--line)" />
          </g>
        })}
        <line x1={x(current)} x2={x(current)} y1={4} y2={height - 4} stroke="currentColor" strokeDasharray="3 4" opacity={0.55} />
        {series.map((rows, i) => {
          const line = data.series[i]!
          if (solo && solo !== line) return null
          return <g key={line.nodeId} stroke={color(i)}>
            {rows.map((v, j) => {
              const previous = rows[j - 1]
              const interrupted = previous && samples[i]!.some(r => r.reason === 'quality' &&
                byTime(r, previous) > 0 && byTime(r, v) < 0)
              return <g key={v.id}>
                {previous && !interrupted && previous.freshUntil > v.sampledAt &&
                  <line x1={x(previous.sampledAt)} y1={y(previous)} x2={x(v.sampledAt)} y2={y(v)}
                    strokeWidth={2.5} strokeDasharray={i && !solo ? (3 + i) + ' 5' : undefined} />}
                <circle cx={x(v.sampledAt)} cy={y(v)} r={current === v.sampledAt ? 5 : 3.5} strokeWidth={2}
                  fill={v.stale ? 'var(--subtle)' : color(i)} onClick={() => move(v.sampledAt)}
                  onPointerEnter={() => point({ name: line.name, sample: v })} onPointerLeave={() => point(undefined)} />
              </g>
            })}
          </g>
        })}
      </svg>
      {hover && <div role="tooltip" className={c.tip} style={y(hover.sample) > height / 2 ? { top: 0 } : { bottom: 0 }}>
        {hover.name} · {hover.sample.valueJson}{data.unit}{hover.sample.stale && '（已过期）'}<br />{stamp(hover.sample.sampledAt)}
      </div>}
    </div>
    <div className={c.axis}><span>{stamp(start)}</span>{end !== start && <span>{stamp(end)}</span>}</div>
    {times.length > 1 && <input type="range" className={c.range} aria-label="核对采样时刻" min={0} max={times.length - 1}
      value={times.indexOf(current)} aria-valuetext={stamp(current)} onChange={e => move(times[Number(e.target.value)])} />}
    {missing && <div className={s.note}>原选时刻已移出本次采样范围，图中显示最新时刻。</div>}
    <div className={s.actions}>
      <span className={c.time}>{cursor == null || missing ? '最新时刻' : '选中时刻'} {stamp(current)}。{multi && '较早读数仅供参考，不补入该毫秒。'}</span>
      {follow}
    </div>
    <div className={s.actions} aria-live="polite">
      {data.series.map((line, i) => <span className={c.legend} key={line.nodeId}>
        <i className={c.dot} style={{ background: color(i) }} />
        <span>{multi && i + 1 + ' · '}{line.name}　{atTime(samples[i]!, current, data.unit)}</span>
      </span>)}
    </div>
  </figure>
}
