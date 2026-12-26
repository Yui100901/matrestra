import { useState } from 'react'
import { Button, Checkbox } from 'antd'
import { NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import NextStep from '../../patterns/NextStep'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import { NoticePanel } from './History'
import { ErrorLine, kinds, Pager, time } from './common'
import s from '../../patterns/Fields.module.css'

function Subscriptions({ readable, names, before, jump, query, alertsOnly, filter }: {
  readable: Set<string>; names: Map<string, string>; before: number; jump: (n: number) => void
  query: ReturnType<typeof useQuery<'eventFeed'>>; alertsOnly: boolean; filter: (value: boolean) => void
}) {
  const { data, error, reload } = query
  return <Panel title="我的订阅记录" extra={<Button onClick={reload}>刷新订阅</Button>}>
    <Checkbox checked={alertsOnly} onChange={e => { filter(e.target.checked); jump(0) }}>仅看告警与恢复</Checkbox>
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
      {!data.items.length && <NextStep kind="empty" message="暂无符合条件的订阅记录。选择一台设备，在「告警与订阅」中确认要订阅的字段。"
        action={<PageLink to="telemetry" label="去订阅字段" params={{ panel: 'feed', subscribe: '1' }} />} />}
      {data.items.map(v => <div className={s.row} key={v.id} data-list-row={'event-' + v.id}>
        <div className={s.grow}>
          <div>{names.get(v.nodeId) ?? v.nodeId}</div>
          <strong>{kinds[v.kind] ?? v.kind}</strong> · {v.field}
          <div className={s.muted}>{time(v.at)} · 事件 {v.id}</div>
        </div>
        {readable.has(v.nodeId) && <NodeLink to="nodes" node={v.nodeId} label="节点详情" />}
        <PageLink to="telemetry" label="查看节点告警" params={{ node: v.nodeId, panel: 'feed', field: v.field }} />
      </div>)}
      <Pager before={before} next={data.next} jump={jump} />
    </>}
  </Panel>
}

export default function Center({ client, account }: Context) {
  const notices = has(account, 'notices.read')
  const events = has(account, 'events.read')
  const read = has(account, 'telemetry.read') || has(account, 'telemetry.events')
  const follow = events && read && has(account, 'events.subscribe')
  const { memory, links } = useNavigation()
  const grants = useRead(client, 'capabilities', has(account, 'nodes.read') && links.some(v => v.id === 'nodes'))
  const readable = new Set(grants.data?.objects.filter(o => o.module === 'nodes' && o.actions.includes('nodes.read')).map(o => o.id))
  const saved = memory.filters?.inbox
  const [before, jump] = useState(saved?.before ?? 0)
  const [unread, only] = useState(saved?.unread ?? true)
  const [feedBefore, move] = useState(saved?.feedBefore ?? 0)
  const [alertsOnly, filter] = useState(saved?.alertsOnly ?? true)
  const inbox = useQuery(client, 'noticesList', { nodeId: '', before, all: true, unread }, notices)
  const feed = useQuery(client, 'eventFeed', { nodeId: '', field: '', mine: true, all: true, alertsOnly, before: feedBefore }, follow)
  const ready = (!notices || !!inbox.data || !!inbox.error) && (!follow || !!feed.data || !!feed.error)
  useListPosition(memory, ready, { keyword: '', inbox: { before, unread, feedBefore, alertsOnly } })
  const list = useRead(client, 'telemetryNodes', read)
  const names = new Map(list.data?.map(v => [v.id, v.name]))
  return <div className={s.stack}>
    <PageHeader title="通知与告警" description="汇总本空间内本人仍有权查看的通知和订阅记录。标为已读只影响自己的收件箱。"
      actions={<><PageLink to="device-overview" /><PageLink to="telemetry" label="前往设备观测" /></>} />
    {notices && <NoticePanel client={client} readable={readable} names={names} before={before} jump={jump} query={inbox} unread={unread} only={only} />}
    {events && (follow ? <Subscriptions readable={readable} names={names} before={feedBefore} jump={move} query={feed} alertsOnly={alertsOnly} filter={filter} /> :
      <NextStep kind="readonly" message="查看订阅告警需要对应设备的订阅权限和属性或事件读取权限，请向管理员申请。" />)}
  </div>
}
