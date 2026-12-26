import { useState } from 'react'
import { Button, Checkbox } from 'antd'
import { PageLink } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import { Inbox } from './History'
import { ErrorLine, kinds, Pager, time } from './common'
import s from '../../patterns/Fields.module.css'

function Subscriptions({ client, names }: Pick<Context, 'client'> & { names: Map<string, string> }) {
  const [before, jump] = useState(0)
  const [alertsOnly, filter] = useState(true)
  const { data, error, reload } = useQuery(client, 'eventFeed', { nodeId: '', field: '', mine: true, all: true, alertsOnly, before })
  return <Panel title="我的订阅记录" extra={<Button onClick={reload}>刷新订阅</Button>}>
    <Checkbox checked={alertsOnly} onChange={e => { filter(e.target.checked); jump(0) }}>仅看告警与恢复</Checkbox>
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
      {!data.items.length && <NextStep kind="empty" message="暂无符合条件的订阅记录。可在设备观测中选择节点，打开「告警与订阅」订阅字段。" />}
      {data.items.map(v => <div className={s.row} key={v.id}>
        <div className={s.grow}>
          <div>{names.get(v.nodeId) ?? v.nodeId}</div>
          <strong>{kinds[v.kind] ?? v.kind}</strong> · {v.field}
          <div className={s.muted}>{time(v.at)} · 事件 {v.id}</div>
        </div>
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
  const list = useRead(client, 'telemetryNodes', read)
  const names = new Map(list.data?.map(v => [v.id, v.name]))
  return <div className={s.stack}>
    <PageHeader title="通知与告警" description="汇总本空间内本人仍有权查看的通知和订阅记录。标为已读只影响自己的收件箱。"
      actions={<PageLink to="telemetry" label="前往设备观测" />} />
    {notices && <Inbox client={client} names={names} id="" />}
    {events && (read && has(account, 'events.subscribe') ? <Subscriptions client={client} names={names} /> :
      <NextStep kind="readonly" message="查看订阅告警需要对应设备的订阅权限和属性或事件读取权限，请向管理员申请。" />)}
  </div>
}
