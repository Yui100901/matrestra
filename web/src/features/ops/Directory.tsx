import { useState } from 'react'
import { Button, Input, Select, Tag } from 'antd'
import type { OpsPage, OpsPlan, OpsSummary } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import ResourceName from '../../patterns/ResourceName'
import NextStep from '../../patterns/NextStep'
import { actions } from './Definition'
import { timingLabel, zoned } from './Timing'
import s from '../../patterns/Fields.module.css'

const size = 10
const filterOptions = [
  ['', '全部状态'], ['empty', '无可见批次'], ['running', '执行中'], ['paused', '已暂停'],
  ['review', '待核对'], ['success', '已成功'], ['failed', '已失败'], ['blocked', '已阻断'], ['stopped', '已结束'],
].map(([value, label]) => ({ value: value!, label: label! }))
const stateOf = (v?: OpsSummary) => v?.stopped ? 'stopped' : v?.status ?? 'empty'
const status = (v?: OpsSummary) => filterOptions.find(f => f.value === stateOf(v))?.label ?? '状态待核对'
const date = (ms: number) => new Date(ms).toLocaleString()

export function Schedule({ plan }: { plan: OpsPlan }) {
  const d = plan.definition
  return <div className={s.muted}>
    {d.cron ? '定时 · ' + timingLabel(d.cron) + ' · ' + d.zone + (plan.nextAt ? ' · 下次 ' + zoned(plan.nextAt, d.zone) :
      d.cron.startsWith('@once ') ? ' · 单次计划已结束或暂停' : ' · 已暂停，请核对并重新保存计划') : '手动执行'}
  </div>
}

export function Recent({ run }: { run?: OpsSummary }) {
  return <div className={s.actions}>
    <span>最近批次</span>
    <Tag color={run?.status === 'success' ? 'green' : run && !run.stopped && run.status !== 'running' ? 'orange' : undefined}>{status(run)}</Tag>
    {run && <span className={s.muted}>{date(run.startedAt)} · {actions[run.kind]} · 失败 {run.failed} · 未开始 {run.pending}</span>}
  </div>
}

export function recentRuns(page: OpsPage) {
  const recent = new Map<string, OpsSummary>()
  for (const v of [...page.runs, ...(page.earlierRuns ?? [])]) {
    if (v.planId && !recent.has(v.planId)) recent.set(v.planId, v)
  }
  return recent
}

export function OldPause({ plan }: { plan: OpsPlan }) {
  const { navigate } = useNavigation()
  const id = plan.earlierPause?.id
  return id ? <Button onClick={() => navigate('/console/ops?' + new URLSearchParams({ run: id }))}>查看旧暂停项</Button> : null
}

export default function Directory({ page }: { page: OpsPage }) {
  const { navigate, memory } = useNavigation()
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [filter, setFilter] = useState(memory.filters?.filter ?? '')
  const [kind, mode] = useState(memory.filters?.kind ?? '')
  const [offset, move] = useState(memory.filters?.offset ?? 0)
  const latest = recentRuns(page)
  const term = keyword.trim().toLowerCase()
  const matches = page.plans.filter(({ definition: d }) =>
    (!term || [d.name, d.id, actions[d.kind], ...d.nodes].some(value => value?.toLowerCase().includes(term)))
    && (!kind || kind === (d.cron ? 'scheduled' : 'manual'))
    && (!filter || stateOf(latest.get(d.id)) === filter))
  const start = Math.min(offset, Math.max(0, Math.floor((matches.length - 1) / size) * size))
  const rows = matches.slice(start, start + size)
  function clear() { search(''); setFilter(''); mode(''); move(0) }
  useListPosition(memory, true, { keyword, filter, kind, offset: start })
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>查找方案<Input allowClear aria-label="查找方案" placeholder="名称、编号、操作类型或主机编号"
        value={keyword} onChange={e => { search(e.target.value); move(0) }} /></label>
      <div className={s.field}>最近批次状态<Select aria-label="筛选最近批次" options={filterOptions} value={filter}
        onChange={v => { setFilter(v); move(0) }} /></div>
      <div className={s.field}>执行方式<Select aria-label="筛选执行方式" value={kind}
        options={[{ value: '', label: '全部方式' }, { value: 'manual', label: '手动' }, { value: 'scheduled', label: '定时' }]}
        onChange={v => { mode(v); move(0) }} /></div>
    </div>
    {!rows.length ? <NextStep kind="filtered" clear={clear} /> : <>
      <div className={s.actions}>
        <span className={s.muted} role="status">显示 {start + 1}–{start + rows.length}，共 {matches.length} 个方案</span>
        {(keyword || filter || kind) && <Button onClick={clear}>清空条件</Button>}
        {matches.length > size && <>
          <Button disabled={!start} onClick={() => move(start - size)}>上一页方案</Button>
          <Button disabled={start + rows.length >= matches.length} onClick={() => move(start + size)}>下一页方案</Button>
        </>}
      </div>
      {rows.map(plan => {
        const d = plan.definition
        const run = latest.get(d.id)
        return <div key={d.id} className={s.row} data-list-row={d.id} role="group" aria-label={'运维方案 ' + d.name}>
          <div className={s.grow}>
            <ResourceName to="ops" params={{ plan: d.id }} name={d.name} /> · {actions[d.kind]} · {d.nodes.length} 台 · {d.batches.length} 批
            <Schedule plan={plan} />
            <Recent run={run} />
          </div>
          <OldPause plan={plan} />
          {run && <PageLink to="ops" params={{ run: run.id }} label="查看最近批次" />}
          <Button onClick={() => navigate('/console/ops?' + new URLSearchParams({ plan: d.id }))}>查看方案</Button>
        </div>
      })}
    </>}
  </div>
}
