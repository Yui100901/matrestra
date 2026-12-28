import { useEffect, useState } from 'react'
import { Button, Input, InputNumber, Select } from 'antd'
import type { Client } from '../../api/client'
import type { OpsDefinition } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

const options = [
  { value: 'daily', label: '每天' }, { value: 'weekly', label: '每周' },
  { value: 'interval', label: '固定间隔' }, { value: 'once', label: '单次' },
  { value: 'cron', label: '自定义 Cron' },
]

function rule(spec: string): string {
  if (spec.startsWith('@once ')) return 'once'
  if (spec.startsWith('@every ')) return 'interval'
  return 'cron'
}

export function timingLabel(spec: string) {
  switch (rule(spec)) {
    case 'interval': return '每 ' + spec.slice(7, -1) + ' 秒'
    case 'once': return '单次 · ' + spec.slice(6).replace('T', ' ')
    default: return spec
  }
}

export function zoned(ms: number, timeZone: string) {
  try {
    return new Intl.DateTimeFormat('zh-CN', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit',
      hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23', timeZoneName: 'shortOffset' }).format(ms)
  } catch {
    return new Date(ms).toISOString()
  }
}

export function useTimingPreview(client: Client, d?: OpsDefinition) {
  const cron = d?.cron ?? ''
  const zone = d?.zone ?? ''
  const key = cron && zone && d?.missed ? JSON.stringify([cron, zone]) : ''
  const [settled, ready] = useState('')
  useEffect(() => {
    if (!key) { ready(''); return }
    const timer = window.setTimeout(() => ready(key), 200)
    return () => window.clearTimeout(timer)
  }, [key])
  return useQuery(client, 'opsSchedulePreview', { cron, zone }, !!key && key === settled)
}

export function Occurrences({ zone, cron, starts }: { zone: string; cron: string; starts: number[] }) {
  return <div className={s.note} role="group" aria-label="计划时间预览">
    <strong>下次触发 · {zoned(starts[0]!, zone)}</strong>
    {starts.slice(1).map(at => <div key={at} className={s.muted}>{zoned(at, zone)}</div>)}
    {rule(cron) === 'interval' && <div>从保存时开始计时，预览以当前时间估算。</div>}
    {rule(cron) === 'once' && <div>仅触发一次。夏令时结束时若同一时刻出现两次，采用较早的一次。</div>}
  </div>
}

export default function Timing({ value: d, update, preview }: {
  value: OpsDefinition; update: (v: Partial<OpsDefinition>) => void; preview: ReturnType<typeof useTimingPreview>
}) {
  const [type, select] = useState(() => rule(d.cron))
  const [clock, setClock] = useState('09:00')
  const [weekday, setDay] = useState(1)
  function preset(cron: string) {
    select('cron')
    update({ cron })
  }
  function repeating(next: string, time: string, day: number) {
    const [hour, minute] = time.split(':')
    return time ? Number(minute) + ' ' + Number(hour) + ' * * ' + (next === 'weekly' ? day : '*') : ''
  }
  function change(next: string) {
    select(next)
    update({ cron: next === 'interval' ? '@every 3600s' : next === 'once' ? '' :
      next === 'cron' ? (type === 'daily' || type === 'weekly' ? d.cron : '0 9 * * *') : repeating(next, clock, weekday) })
  }
  return <div className={s.stack}>
    <div className={s.actions}>
      <span>常用周期</span>
      <Button size="small" onClick={() => preset('0 * * * *')}>每小时整点</Button>
      <Button size="small" onClick={() => preset('0 9 * * *')}>每天 09:00</Button>
      <Button size="small" onClick={() => preset('0 9 * * 1-5')}>周一至周五 09:00</Button>
    </div>
    <div className={s.fields}>
      <div className={s.field}>计划周期<Select aria-label="计划周期" value={type} options={options} onChange={change} /></div>
      {type === 'cron' && <label className={s.field}>五段 Cron<Input value={d.cron} maxLength={128}
        placeholder="分钟 小时 日 月 星期" onChange={e => update({ cron: e.target.value })} /></label>}
      {(type === 'daily' || type === 'weekly') && <label className={s.field}>当地执行时间<Input type="time" value={clock}
        onChange={e => { setClock(e.target.value); update({ cron: repeating(type, e.target.value, weekday) }) }} /></label>}
      {type === 'weekly' && <div className={s.field}>星期<Select aria-label="计划星期" value={weekday}
        options={Array.from('日一二三四五六', (day, value) => ({ label: '星期' + day, value }))}
        onChange={day => { setDay(day); update({ cron: repeating(type, clock, day) }) }} /></div>}
      {type === 'once' && <label className={s.field}>单次执行时间<Input type="datetime-local" value={d.cron.slice(6)}
        onChange={e => update({ cron: e.target.value && '@once ' + e.target.value })} /></label>}
      {type === 'interval' && <div className={s.field}>执行间隔（秒）<InputNumber aria-label="执行间隔（秒）"
        precision={0} min={1} max={31536000} value={d.cron ? Number(d.cron.slice(7, -1)) : null}
        onChange={n => update({ cron: n == null ? '' : '@every ' + n + 's' })} /></div>}
      <label className={s.field}>时区<Input value={d.zone} maxLength={80} placeholder="Asia/Shanghai"
        onChange={e => update({ zone: e.target.value })} /></label>
      <div className={s.field}>漏跑策略<Select aria-label="漏跑策略" value={d.missed}
        options={[{ value: 'skip', label: '记录并跳过' }, { value: 'once', label: '合并补跑一次' }]}
        onChange={missed => update({ missed })} /></div>
    </div>
    {preview.data?.starts.length ? <Occurrences zone={d.zone} cron={d.cron} starts={preview.data.starts} /> :
      preview.error ? <div className={s.problem} role="alert">无法推算计划时间，请核对时区、周期和未来日期。{preview.error}</div> :
        <span className={s.muted}>{d.cron && d.zone ? '正在推算下次触发时间…' : '请填写执行时间和时区。'}</span>}
    <div><Button size="small" disabled={!d.cron || !d.zone} onClick={preview.reload}>刷新计划时间</Button></div>
  </div>
}
