import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { Reading } from '../../api/generated'
import { NodeLink, PageLink } from '../../patterns/Navigation'
import Trend from './Trend'
import AlarmSnapshot from './AlarmSnapshot'
import { endpoints } from '../../api/routes'
import { numeric } from './readingTrend'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import { fieldKey, fieldName } from '../../patterns/deviceFields'
import { LoadState, Panel, Status } from '../../ui'
import { ErrorLine, kinds, Pager, time, type Selection } from './common'
import s from '../../patterns/Fields.module.css'

const reasons: Record<string, string> = {
  order: '乱序', retained: '保留消息', history: '历史补报', stale: '到达时已过期', quality: '质量未达标',
}
const quality: Record<string, string> = { good: '良好', uncertain: '不确定', bad: '不良' }

function SampleTrend({ items, unit }: {
  items: Reading[]
  unit: (typeId: string, version: number, key: string) => string
}) {
  const [property, pick] = useState('')
  const [cursor, move] = useState<number>()
  // History is paged by receipt. Never join two schema versions or infer an
  // old field's unit from the current schema.
  const groups = new Map<string, Reading[]>()
  for (const sample of items) {
    const id = JSON.stringify([sample.typeId, sample.capability, sample.key])
    if (!groups.has(id)) groups.set(id, [])
    groups.get(id)!.push(sample)
  }
  const options = [...groups].filter(([, rows]) => rows.some(numeric)).map(([value, rows]) => {
    const sample = rows[0]!
    return { value, label: fieldName(sample.key) + ' · 能力 v' + sample.capability }
  })
  const selected = options.find(v => v.value === property) ?? options[0]
  if (!selected) return null
  const samples = groups.get(selected.value)!
  const { typeId, capability, key } = samples[0]!
  return <div className={s.stack}>
    {options.length > 1 && <label className={s.field}>趋势属性
      <Select aria-label="趋势属性" options={options} value={selected.value} onChange={v => { pick(v); move(undefined) }} />
    </label>}
    <Trend key={selected.value} data={{ series: [{ nodeId: selected.value, name: selected.label, samples }], unit: unit(typeId, capability, key) }}
      cursor={cursor} move={move} />
  </div>
}

export function History({ client, id, events, rights }: Selection & { events: boolean }) {
  const [before, jump] = useState(0)
  const [field, filter] = useState('')
  const [text, edit] = useState('')
  const schema = useQuery(client, 'telemetryRead', { id }, !events && rights.includes('telemetry.read')).data
  function unit(typeId: string, version: number, key: string) {
    if (schema?.node.typeId !== typeId || schema.node.version !== version) return ''
    return schema.properties.find(p => p.field.key === key)?.field.unit ?? ''
  }
  const { data, error, reload } = useQuery(client, events ? 'telemetryEvents' : 'telemetryHistory',
    { nodeId: id, before, key: field })
  return <Panel title={events ? '设备事件记录' : '历史样本记录'}>
    <form className={s.actions} onSubmit={e => { e.preventDefault(); jump(0); filter(fieldKey(text)); reload() }}>
      <Input className={s.grow} aria-label="筛选字段键" placeholder={events ? '事件名或键，如告警、alert' : '名称或键，如亮度、brightness'} maxLength={48} value={text}
        allowClear onChange={e => edit(e.target.value)} />
      <Button htmlType="submit">查询记录</Button>
    </form>
    {!events && data && <SampleTrend items={data.items} unit={unit} />}
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
      {!data.items.length && <LoadState state="empty" />}
      {data.items.map(v => <div className={s.row} key={v.id}>
        <div className={s.grow}>
          <strong>{fieldName(v.key)}</strong> · 能力 v{v.capability} · 会话 {v.generation} · 序号 {v.sequence}
          <div className={s.muted}>采样 {time(v.sampledAt)} · 接收 {time(v.receivedAt)}</div>
          <pre className={s.wrap}>{v.valueJson}{unit(v.typeId, v.capability, v.key)}</pre>
        </div>
        <Status tone={v.quality === 'good' ? 'success' : 'warning'}>质量{quality[v.quality] ?? v.quality}</Status>
        {v.reason && <Status tone="warning">仅存档 · {reasons[v.reason] ?? v.reason}</Status>}
        {v.stale && <Status>已过期</Status>}
      </div>)}
      <Pager before={before} next={data.next} jump={jump} />
    </>}
  </Panel>
}

export function Inbox({ client, id, rights }: Pick<Selection, 'client' | 'id' | 'rights'>) {
  const [before, jump] = useState(0)
  const query = useQuery(client, 'noticesList', { nodeId: id, before, all: false, unread: false })
  const snapshots = ['events.read', 'events.subscribe', 'telemetry.read'].every(v => rights.includes(v))
  return <NoticePanel client={client} snapshots={snapshots} query={query} before={before} jump={jump} />
}

export function NoticePanel({ client, readable, names, before, jump, query, unread, only, snapshots }: {
  snapshots: boolean
  client: Selection['client']; names?: Map<string, string>; readable?: Set<string>; before: number; jump: (n: number) => void
  query: ReturnType<typeof useQuery<'noticesList'>>; unread?: boolean; only?: (value: boolean) => void
}) {
  const { data, error, reload } = query
  const eventIds = data?.items.filter(v => ['sustained', 'recovery'].includes(v.kind)).map(v => v.eventId) ?? []
  // Notices only hold identifiers. Resolve each page of alarms in one query
  // against live subscription, event and telemetry read permissions.
  const alarms = useQuery(client, 'eventFeed', { nodeId: '', field: '', mine: true, all: true, alertsOnly: true, before: 0, eventIds },
    !!endpoints.eventFeed && snapshots && !!eventIds.length)
  const byEvent = new Map(alarms.data?.items.map(v => [v.id, v]))
  const action = useAction()
  function mark(key: string, nodeId: string) {
    void action.run(async () => { await client.call('noticesRead', { id: key, nodeId }); reload() })
  }
  return <Panel title={names ? '跨节点站内通知' : '本节点通知'} extra={<Button onClick={reload}>刷新通知</Button>}>
    {only && <Checkbox checked={unread} onChange={e => { only(e.target.checked); jump(0) }}>仅看未读</Checkbox>}
    {action.error && <Alert type="error" title={action.error} />}
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
      {!data.items.length && <LoadState state="empty" />}
      {data.items.map(v => <div className={s.row} key={v.id} data-list-row={'notice-' + v.id}>
        <div className={s.grow}>
          {names && <div>{names.get(v.nodeId) ?? v.nodeId}</div>}
          <strong>{kinds[v.kind] ?? v.kind}</strong> · {v.field}
          {byEvent.has(v.eventId) && <AlarmSnapshot event={byEvent.get(v.eventId)!} />}
          <div className={s.muted}>{time(v.at)} · 事件 <CopyableID value={v.eventId} label="复制事件编号" /></div>
        </div>
        {readable?.has(v.nodeId) && <NodeLink to="nodes" node={v.nodeId} label="节点详情" />}
        {byEvent.has(v.eventId) && <PageLink to="telemetry" label="定位历史事件"
          params={{ node: v.nodeId, panel: 'feed', field: v.field, event: v.eventId }} />}
        {names && <PageLink to="telemetry" label="查看节点通知" params={{ node: v.nodeId, panel: 'inbox' }} />}
        {v.readAt ? <Status>已读 · {time(v.readAt)}</Status> :
          <Button disabled={action.busy} onClick={() => mark(v.id, v.nodeId)}>标为已读</Button>}
      </div>)}
      <Pager before={before} next={data.next} jump={jump} />
    </>}
  </Panel>
}
