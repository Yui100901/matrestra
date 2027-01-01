import { useLayoutEffect, useMemo, useState } from 'react'
import { Alert, Button, Checkbox, Pagination, Select, Tag } from 'antd'
import { endpoints } from '../../api/routes'
import type { WeekQuery } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from './Workspace'
import { calendarDays, calendarZone, dateIn, localZone, moveDate, readCalendar, validDay, visibleDay, zones,
  type CalendarSelection, type Occurrence, type Source } from './week'
import s from '../../patterns/Fields.module.css'
import c from './Calendar.module.css'

const sources = {
  services: { label: '维护静默', endpoint: 'serviceWeek' },
  ops: { label: '运维计划', endpoint: 'opsWeek' },
  engine: { label: '定时执行图', endpoint: 'graphWeek' },
} as const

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
  const { memory, workspace, params, replaceQuery } = useNavigation()
  const [selection, set] = useState(() => readCalendar(params, memory.filters?.calendar ?? workspace.calendar))
  const { day, zone, page, inactive, conflicts, invalid } = selection
  const [anchor, load] = useState(day)
  const q = { day: anchor, zone }
  const service = useWeek(props, 'services', q)
  const ops = useWeek(props, 'ops', q)
  const graphs = useWeek(props, 'engine', q)
  const available = [service, ops, graphs].filter(v => v.enabled)
  const waiting = available.some(v => !v.data && !v.error)
  const incomplete = available.some(v => v.error && !v.denied)
  const limited = available.some(v => v.data?.limited)
  const bounds = available.find(v => v.data)?.data?.days ?? []
  const names = new Set(available.flatMap(v => v.data?.items.map(item => item.zone) ?? []))
  const choices = Array.from(new Set([localZone, zone, ...zones, ...Array.from(names, calendarZone).filter(v => v !== undefined)]))
  const groups = useMemo(() => calendarDays([service, ops, graphs].flatMap(v =>
    v.data ? [{ source: v.source, page: v.data }] : []), inactive), [service.data, ops.data, graphs.data, inactive])
  const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: zone, month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', timeZoneName: 'shortOffset', hourCycle: 'h23' })
  const index = bounds.findIndex(stamp => dateIn(zone, stamp) === day)
  const days = groups.map(items => visibleDay(items, conflicts))
  const { rows, total, overlap } = days[index] ?? visibleDay([], conflicts)
  // Clamp the visible list immediately, but retain the requested page for a
  // pending or retryable source. A denied source cannot add visible rows.
  const current = Math.min(page, Math.ceil(rows.length / size) || 1)
  const requested = waiting || incomplete ? page : current
  const calendar = { day, zone, page: requested, inactive, conflicts }
  useListPosition(memory, !waiting, { keyword: '', calendar })
  useLayoutEffect(() => {
    workspace.calendar = calendar
    if (page !== requested) set(v => ({ ...v, page: requested, invalid: true }))
    replaceQuery(query => {
      for (const key of [...query.keys()]) query.delete(key)
      query.set('day', day)
      query.set('zone', zone)
      query.set('conflicts', conflicts ? '1' : '0')
      query.set('inactive', inactive ? '1' : '0')
      query.set('page', String(requested))
    })
  }, [workspace, replaceQuery, day, zone, page, requested, inactive, conflicts])
  function change(patch: Partial<CalendarSelection>) {
    set(v => ({ ...v, page: 1, invalid: false, ...patch }))
  }
  function go(next: string) {
    if (!validDay(next)) return
    change({ day: next }); load(next)
  }
  return <div className={s.stack}>
    <PageHeader title="计划周历"
      actions={<Button onClick={() => available.forEach(v => v.reload())}>刷新周历</Button>} />
    <Panel>
      <div className={s.stack}>
        {invalid && <Alert type="warning" title="部分周历参数无效或页码超出可见范围，已自动调整。" />}
        <div className={c.selection}>
          <label className={s.field}>选择日期<input className={c.date} type="date" aria-label="选择日期" value={day}
            min="1971-01-01" max="9998-12-31" onChange={e => go(e.target.value)} /></label>
          <label className={s.field}>显示时区<Select aria-label="显示时区" value={zone} options={choices.map(v => ({ label: v, value: v }))}
            onChange={next => { change({ zone: next }); load(day) }} /></label>
        </div>
        <div className={s.actions}>
          <div className={c.buttons}>
            <Button onClick={() => go(moveDate(day, -7))}>上周</Button>
            <Button onClick={() => go(dateIn(zone))}>今天</Button>
            <Button onClick={() => go(moveDate(day, 7))}>下周</Button>
          </div>
          <div className={s.actions}>
            <Checkbox checked={conflicts} onChange={e => change({ conflicts: e.target.checked })}>只看时间重叠</Checkbox>
            {graphs.enabled && <Checkbox checked={inactive} onChange={e => change({ inactive: e.target.checked })}>显示停用规则</Checkbox>}
          </div>
        </div>
        {available.filter(v => v.error).map(v => <Alert type="warning" key={v.source} title={v.label + ' · ' + v.error}
          description="此来源暂未纳入重叠检查。" action={<Button onClick={v.reload}>重新读取</Button>} />)}
        {!waiting && incomplete && groups.length > 0 && current !== page && <span className={s.muted}>
          暂按已加载的计划显示第 {current} 页，重新读取后将尝试恢复第 {page} 页。
        </span>}
        {limited && <Alert type="warning" title="计划较多，重叠检查仅覆盖已显示部分。每个来源最多 256 项、40,000 个开始时刻。" />}
        {waiting && <LoadState state="loading" />}
        <div className={c.week}>
          {days.map(({ total, overlap }, i) => {
            if (bounds[i] === bounds[i + 1]) return <div className={c.day} key={'skipped' + i}>
              周{'一二三四五六日'[i]} · 当地跳过此日
            </div>
            const date = dateIn(zone, bounds[i]!)
            return <button type="button" className={c.day} key={date} aria-pressed={day === date} aria-label={date} aria-describedby={'day-' + date}
              disabled={!validDay(date)} onClick={() => change({ day: date })}>
              <strong className={c.caption}>周{'一二三四五六日'[i]}<span>{date.slice(5)}</span></strong>
              <span id={'day-' + date} className={c.counts}>
                <span>共 {total} 项</span>
                {total > 0 && <span className={overlap ? c.issue : s.muted}>重叠 {overlap} 项</span>}
              </span>
            </button>
          })}
        </div>
        <div className={s.muted}>
          维护只静默告警，不会暂停探测或计划。
          <details className={c.help}>
            <summary>时间和重叠如何计算</summary>
            周历按当前配置和所选时区推算，实际执行情况请查看来源。只比较同一资源的维护区间和计划开始时刻，涉及重叠的条目每天各计一次。
          </details>
        </div>
      </div>
    </Panel>
    {!!groups.length && <Panel title={day + ' · ' + rows.length + ' 项'}>
      {!waiting && index >= 0 && (total > 0 || conflicts) && <div className={s.muted} role="status">
        当天共 {total} 项 · 重叠 {overlap} 项 · {conflicts ? '只看重叠' : '显示全部'} {rows.length} 项
      </div>}
      {!rows.length && !waiting && <span>{index < 0 ? '在当前时区找不到所选日期，请选择其他日期。'
        : conflicts && total ? '当天有可见条目，没有发现同一资源的时间重叠。' : '这一天没有可见的计划或维护窗口。'}</span>}
      {!waiting && conflicts && total > 0 && <div><Button onClick={() => change({ conflicts: false })}>查看当天全部</Button></div>}
      {rows.slice((current - 1) * size, current * size).map(v => <Detail item={v} clock={clock} key={v.source + v.plan.id + v.at} />)}
      {!waiting && <Pagination simple hideOnSinglePage current={current} pageSize={size} total={rows.length} onChange={page => change({ page })} />}
    </Panel>}
  </div>
}
