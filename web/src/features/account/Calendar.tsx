import { useMemo, useState } from 'react'
import { Alert, Button, Checkbox, Pagination, Select, Tag } from 'antd'
import { endpoints } from '../../api/routes'
import type { WeekQuery } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from './Workspace'
import { calendarDays, dateIn, moveDate, type Occurrence, type Source } from './week'
import s from '../../patterns/Fields.module.css'
import c from './Calendar.module.css'

const sources = {
  services: { label: '维护静默', endpoint: 'serviceWeek' },
  ops: { label: '运维计划', endpoint: 'opsWeek' },
  engine: { label: '定时执行图', endpoint: 'graphWeek' },
} as const

const local = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
const zones = ['UTC', 'Asia/Shanghai', 'Asia/Tokyo', 'Asia/Singapore', 'Asia/Kolkata', 'Europe/London',
  'Europe/Paris', 'America/New_York', 'America/Los_Angeles', 'Australia/Sydney']
const size = 24

function useWeek({ client, account }: Context, source: Source, q: WeekQuery) {
  const { endpoint, label } = sources[source]
  const enabled = !!endpoints[endpoint] && account.scoped.includes(source + '.read')
  const result = useQuery(client, endpoint, q, enabled)
  return { source, label, enabled, ...result }
}
function Detail({ item, clock }: { item: Occurrence; clock: Intl.DateTimeFormat }) {
  const { plan: v, at, conflict, source } = item
  const params: Record<string, string> = source === 'engine' ? { graph: v.parent, rule: v.id }
    : source === 'services' ? { service: v.id } : { plan: v.id }
  return <article className={s.row} data-list-row={source + v.id + at} aria-label={v.name}>
    <div className={c.when}>
      <time dateTime={new Date(at).toISOString()}>{clock.format(at)}</time>
      {v.end > 0 && <span>至 {clock.format(v.end)}</span>}
    </div>
    <div className={s.grow}>
      <div><Tag color={!v.enabled ? 'default' : source === 'services' ? 'orange' : 'blue'}>{sources[source].label}</Tag>
        <strong>{v.name}</strong></div>
      {!v.enabled && <div>已停用或版本过期，不会按此规则执行</div>}
      {v.cron && <div className={s.code}>{v.cron} · {v.zone}</div>}
      {v.targets.length ? <div className={s.code}>关联资源　{v.targets.join('、')}</div> : <div className={s.muted}>无可核对的关联资源</div>}
      {conflict && <div className={c.issue}>同一资源时间重叠 · {conflict}</div>}
    </div>
    <PageLink to={source} params={params} label="查看来源" />
  </article>
}

export default function Calendar(props: Context) {
  const { memory } = useNavigation()
  const old = memory.filters?.calendar
  const [zone, setZone] = useState(old?.zone ?? local)
  const [day, select] = useState(old?.day ?? dateIn(zone))
  const [anchor, load] = useState(day)
  const [page, paginate] = useState(old?.page ?? 1)
  const [inactive, include] = useState(old?.inactive ?? false)
  const [conflicts, restrict] = useState(old?.conflicts ?? false)
  const q = { day: anchor, zone }
  const service = useWeek(props, 'services', q)
  const ops = useWeek(props, 'ops', q)
  const graphs = useWeek(props, 'engine', q)
  const available = [service, ops, graphs].filter(v => v.enabled)
  const waiting = available.some(v => !v.data && !v.error)
  const limited = available.some(v => v.data?.limited)
  const bounds = available.find(v => v.data)?.data?.days ?? []
  const choices = Array.from(new Set([local, ...zones, ...available.flatMap(v => v.data?.items.map(item => item.zone) ?? [])]))
    .filter(v => { try { return !!v && !!dateIn(v) } catch { return false } })
  const groups = useMemo(() => calendarDays([service, ops, graphs].flatMap(v =>
    v.data ? [{ source: v.source, page: v.data }] : []), inactive), [service.data, ops.data, graphs.data, inactive])
  const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: zone, month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', timeZoneName: 'shortOffset', hourCycle: 'h23' })
  const index = bounds.findIndex(stamp => dateIn(zone, stamp) === day)
  const rows = groups[index]?.filter(row => !conflicts || !!row.conflict) ?? []
  const current = Math.min(page, Math.ceil(rows.length / size) || 1)
  useListPosition(memory, !waiting, { keyword: '', calendar: { day, zone, page, inactive, conflicts } })
  function go(next: string) {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(next) || next < '1971-01-01' || next > '9998-12-31') return
    select(next); load(next); paginate(1)
  }
  return <div className={s.stack}>
    <PageHeader title="计划周历" description="按当前配置推算，时间以所选时区为准。实际是否执行请查看来源。"
      actions={<Button onClick={() => available.forEach(v => v.reload())}>刷新周历</Button>} />
    <Panel title="按周查看">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.field}>选择日期<input className={c.date} type="date" aria-label="选择日期" value={day}
            min="1971-01-01" max="9998-12-31" onChange={e => go(e.target.value)} /></label>
          <label className={s.field}>显示时区<Select aria-label="显示时区" value={zone} options={choices.map(v => ({ label: v, value: v }))}
            onChange={next => { setZone(next); go(day) }} /></label>
        </div>
        <div className={s.actions}>
          <Button onClick={() => go(moveDate(day, -7))}>上周</Button>
          <Button onClick={() => go(dateIn(zone))}>今天</Button>
          <Button onClick={() => go(moveDate(day, 7))}>下周</Button>
          <Checkbox checked={conflicts} onChange={e => { restrict(e.target.checked); paginate(1) }}>只看时间重叠</Checkbox>
          {graphs.enabled && <Checkbox checked={inactive} onChange={e => { include(e.target.checked); paginate(1) }}>显示停用规则</Checkbox>}
        </div>
        <div className={s.note}>维护窗口只静默告警，探测与其他计划不会自动暂停。按明确关联的资源标识检查重叠，只比较维护区间和计划开始时刻。</div>
        {available.filter(v => v.error).map(v => <Alert type="warning" key={v.source} title={v.label + ' · ' + v.error}
          description="此来源暂未纳入重叠检查。" action={<Button onClick={v.reload}>重新读取</Button>} />)}
        {limited && <Alert type="warning" title="计划较多，重叠检查仅覆盖已显示部分。每个来源最多 256 项、40,000 个开始时刻。" />}
        {waiting && <LoadState state="loading" />}
        <div className={c.week}>
          {groups.map((items, i) => {
            if (bounds[i] === bounds[i + 1]) return <div className={c.day} key={'skipped' + i}>
              周{'一二三四五六日'[i]} · 当地跳过此日
            </div>
            const date = dateIn(zone, bounds[i]!)
            const count = items.filter(v => v.conflict).length
            return <button type="button" className={c.day} key={date} aria-pressed={day === date} aria-label={date}
              onClick={() => { select(date); paginate(1) }}>
              <strong>周{'一二三四五六日'[i]} · {date.slice(5)}</strong>
              <span>{items.length} 项</span>
              {count > 0 && <span className={c.issue}>{count} 项重叠</span>}
            </button>
          })}
        </div>
      </div>
    </Panel>
    {!!groups.length && <Panel title={day + ' · ' + rows.length + ' 项'}>
      {!rows.length && !waiting && <span>{index < 0 ? '在当前时区找不到所选日期，请选择其他日期。'
        : conflicts ? '当天可见计划中没有发现重叠。' : '这一天没有可见的计划或维护窗口。'}</span>}
      {rows.slice((current - 1) * size, current * size).map(v => <Detail item={v} clock={clock} key={v.source + v.plan.id + v.at} />)}
      <Pagination simple hideOnSinglePage current={current} pageSize={size} total={rows.length} onChange={paginate} />
    </Panel>}
  </div>
}
