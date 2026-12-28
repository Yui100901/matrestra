import { useEffect, useState } from 'react'
import { Alert, Button, Input, Modal, Select, Switch } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget, LogSummary, LogTimelinePoint, LogTimelineQuery } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { clock, level, notices } from '../logs/logLine'
import s from '../../patterns/Fields.module.css'
import terminal from '../logs/Viewer.module.css'
import css from './ServiceLogTimeline.module.css'

type Props = {
  client: Client; projectId: string; service: string; name: string
  targets: DeployTarget[]; sources: LogSummary[]; close: () => void
}
const label = (v: LogSummary) => (v.kind === 'journal' ? 'systemd · ' : 'Docker · ') + v.selector.replace(/^name:/, '')
const levels = [
  { value: '', label: '全部级别' }, { value: 'normal', label: '普通' },
  { value: 'warning', label: '警告' }, { value: 'error', label: '错误' },
]

export default function ServiceLogTimeline({ client, projectId, service, name, targets, sources, close }: Props) {
  const [instance, pick] = useState('')
  const [selected, choose] = useState('')
  const [history, retain] = useState(false)
  const available = instance ? sources.filter(v => v.deploymentId === instance) : sources
  const chosen = selected ? available.filter(v => v.id === selected) : available
  const stored = chosen.filter(v => !!v.retentionDays)
  const group = history ? stored : chosen
  const names = new Map(targets.map(t => [t.id, t.name + ' · ' + t.machine.environment]))
  const sourceName = (v: LogSummary) => (names.get(v.deploymentId!) || '') + ' · ' + label(v)
  function changeInstance(value: string) { pick(value); choose(''); retain(false) }
  return <Modal open width={1100} title={'合并日志 · ' + name} onCancel={close} footer={null}>
    <div className={s.stack}>
      <div className={css.filters}>
        <label>服务实例<Select aria-label="查看服务实例" value={instance} onChange={changeInstance}
          options={[{ value: '', label: '全部实例' }, ...targets.filter(t => sources.some(v => v.deploymentId === t.id))
            .map(t => ({ value: t.id, label: names.get(t.id) + ' · ' + t.id.slice(0, 6) }))]} /></label>
        <label>日志位置<Select aria-label="查看日志位置" value={selected} onChange={v => { choose(v); retain(false) }}
          options={[{ value: '', label: '全部来源' }, ...available.map(v => ({ value: v.id, label: sourceName(v) }))]} /></label>
        <label>查询范围<Select aria-label="日志查询范围" value={history ? 'history' : 'live'} onChange={v => retain(v === 'history')}
          options={[{ value: 'live', label: '最近采集' }, { value: 'history', label: '留存历史', disabled: !stored.length }]} /></label>
      </div>
      <div className={s.muted}>{group.length} 个来源 · 按日志时间从新到旧显示，时间为本机时间。
        {history ? '仅包含已开启留存的来源。' : '读取已采集的脱敏内容，不会再次连接服务器。'}
        {history && group.length < chosen.length && '另有 ' + (chosen.length - group.length) + ' 个来源未开启留存。'}
      </div>
      {group.length > 64 ? <Alert type="info" title="来源较多，请先选择实例或日志位置。" /> :
        !group.length ? <Alert type="info" title="来源已变化，请重新选择实例或日志位置。" /> :
        <Timeline key={JSON.stringify([instance, selected, history, group.map(v => [v.id, v.revision, v.canFilter])])}
          client={client} projectId={projectId} service={service} sources={group} history={history} sourceName={sourceName} pick={value => { pick(value); choose('') }} />}
    </div>
  </Modal>
}

type Filters = Pick<LogTimelineQuery, 'from' | 'until' | 'filter' | 'level'>
function Timeline({ client, projectId, service, sources, history, sourceName, pick }: Pick<Props, 'client' | 'projectId' | 'service' | 'sources'> & {
  history: boolean; sourceName: (v: LogSummary) => string; pick: (id: string) => void
}) {
  const [auto, follow] = useState(!history)
  const [filter, search] = useState('')
  const [severity, select] = useState('')
  const [from, since] = useState('')
  const [until, to] = useState('')
  const [filters, apply] = useState<Filters>({})
  const [cursors, move] = useState<LogTimelinePoint[]>([])
  const before = cursors.at(-1)
  const result = useQuery(client, 'logTimeline', {
    projectId, service, sources: sources.map(({ id, revision }) => ({ id, revision })), history, before, ...filters,
  })
  const { data, error } = result
  const names = new Map(sources.map(v => [v.id, sourceName(v)]))
  const instances = new Map(sources.map(v => [v.id, v.deploymentId!]))
  const canFilter = sources.every(v => v.canFilter)
  const start = from ? Date.parse(from) : 0
  const end = until ? Date.parse(until) + 999 : 0
  const badTime = !Number.isFinite(start + end) || start < 0 || end < 0 || !!end && start > end
  const invalid = new TextEncoder().encode(filter).length > 128 || /\p{Cc}/u.test(filter)
  useEffect(() => {
    if (!auto || before || !data) return
    const id = window.setInterval(() => {
      if (document.visibilityState === 'visible') result.refresh()
    }, 10000)
    return () => window.clearInterval(id)
  }, [auto, before, data])
  function refresh(next: Filters) { move([]); apply(next); result.reload() }
  return <>
    {canFilter ? <>
      <div className={css.controls}>
        <Input aria-label="合并日志关键词" placeholder="搜索脱敏内容" allowClear value={filter} onChange={e => search(e.target.value)} />
        <Select aria-label="合并日志级别" value={severity} options={levels} onChange={select} />
        <Input type="datetime-local" step={1} aria-label="日志开始时间" value={from} onChange={e => since(e.target.value)} />
        <Input type="datetime-local" step={1} aria-label="日志结束时间" value={until} onChange={e => to(e.target.value)} />
        <Button type="primary" disabled={badTime || invalid} onClick={() => refresh({ filter, level: severity, from: start, until: end })}>查询日志</Button>
        <Button onClick={() => { search(''); select(''); since(''); to(''); refresh({}) }}>重置</Button>
      </div>
      {badTime && <Alert type="warning" title="请核对开始和结束时间。" />}
      {invalid && <Alert type="warning" title="关键词最多 128 字节，不能包含控制字符。" />}
    </> : <div className={s.muted}>所选范围含仅可查看的来源。请选择有筛选权限的日志位置以使用关键词和时间筛选。</div>}
    <div className={s.actions}>
      {!history && <label><Switch aria-label="自动刷新合并日志" checked={auto} onChange={follow} /> 每 10 秒刷新首页</label>}
      <Button onClick={() => { if (!history) follow(true); refresh(filters) }}>{!auto && !history ? '跟随最新' : '刷新到最新'}</Button>
      <Button disabled={!before} onClick={() => move(cursors.slice(0, -1))}>较新一页</Button>
      <Button disabled={!data?.before} onClick={() => data?.before && move([...cursors, data.before])}>较早一页</Button>
    </div>
    {!!data?.unseen?.length && <div className={s.muted}>等待采集 · {data.unseen.map(id => names.get(id)).join('、')}</div>}
    {error ? <Alert type="error" title={error} /> : !data ? <LoadState state="loading" /> :
      !data.items.length ? <Alert type="info" title={data.before ? '此段无匹配内容，可继续查较早一页。' : '当前范围内没有匹配日志。'} /> :
      <div className={terminal.console}>
        <div className={terminal.bar}>时间 · 实例与来源 · 脱敏内容{canFilter && '　级别按文本推断'}</div>
        <div className={terminal.window} role="region" aria-label="服务合并日志内容" tabIndex={0}
          onScroll={e => { if (auto && !before && e.currentTarget.scrollTop > 4) follow(false) }}>
          {data.items.map(v => <div key={v.sourceId + '/' + v.sequence} className={terminal.line + ' ' + css.row} data-level={level(v)}>
            <time dateTime={new Date(v.at).toISOString()}>{clock.format(v.at)}</time>
            <button type="button" className={css.origin} title="只查看此实例" onClick={() => pick(instances.get(v.sourceId)!)}>{names.get(v.sourceId)}</button>
            <span>{v.notice ? <strong>{notices[v.notice] || '日志存在缺口'}</strong> : v.text}</span>
          </div>)}
        </div>
      </div>}
  </>
}
