import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { DeviceOverview as Snapshot, DeviceOverviewItem } from '../../api/generated'
import { states } from '../../patterns/deviceSession'
import { NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'
import css from './DeviceOverview.module.css'

const health: Record<string, string> = { online: '在线', offline: '离线', disconnected: '已断开' }
const readings: Record<string, string> = { fresh: '读数正常', stale: '读数过期', waiting: '等待本次首报', never: '从未采样', none: '未定义属性' }

function Summary({ data, filter, select }: { data: Snapshot; filter: string; select: (key: string) => void }) {
  const { access, inbox, subscriptions, activeAlerts } = data
  function stat(key: string, label: string, count: number, unit = '台', warn = false) {
    return <button key={key} type="button" aria-pressed={filter === key} onClick={() => select(key)}
      data-warn={warn && count > 0}><span>{label}</span><b>{count}</b> {unit}</button>
  }
  return <div className={css.summary} role="group" aria-label="按状态筛选设备">
    {stat('', '全部设备', data.devices)}
    {access && <>
      {stat('pending', '待接入', access.pending, '台', true)}
      {stat('active', '已准入', access.active)}
      {stat('online', '在线', access.online)}
      {stat('offline', '离线', access.offline, '台', true)}
      {stat('disconnected', '已断开', access.disconnected, '台', true)}
      {stat('inactive', '已暂停或停用', access.inactive)}
    </>}
    {data.readings && <>
      {stat('stale', '读数过期', data.readings.stale, '台', true)}
      {stat('waiting', '等待本次首报', data.readings.waiting)}
      {stat('never', '从未采样', data.readings.never)}
      {stat('fresh', '读数正常', data.readings.fresh)}
    </>}
    {inbox && <>
      {stat('alerts', '未读告警与恢复', inbox.alerts, '条 · ' + inbox.alertDevices + ' 台', true)}
      {stat('unread', '未读记录', inbox.records, '条 · ' + inbox.devices + ' 台')}
    </>}
    {activeAlerts != null && stat('activeAlerts', '当前告警', activeAlerts, '项', true)}
    {subscriptions != null && stat('subscriptions', '生效的订阅', subscriptions, '项')}
  </div>
}

function DeviceRow({ item: v }: { item: DeviceOverviewItem }) {
  const node = v.nodeId
  function observation(panel: string, label: string) {
    return <PageLink to="telemetry" params={{ node, panel }} label={label} />
  }
  const active = v.activeAlerts != null && '告警 ' + v.activeAlerts
  const following = v.subscriptions != null && '订阅 ' + v.subscriptions
  return <div className={s.row} data-list-row={node}>
    <div className={s.grow}>
      {v.name && <strong>{v.name}</strong>}
      <div className={s.code}>{node}</div>
    </div>
    <div className={s.actions}>
      {v.canReadNode && <NodeLink to="nodes" node={node} label="节点详情" />}
      {v.state && <PageLink to="devices" params={{ node }} label={[states[v.state], v.connection && health[v.connection]].filter(Boolean).join(' · ')} />}
      {v.freshness && observation('actual', readings[v.freshness] ?? '查看读数')}
      {!v.freshness && v.events && observation('raw', '查看事件')}
      {(active || following) && observation('feed', [active, following].filter(Boolean).join(' · '))}
      {v.unread && observation('inbox', '未读 ' + v.unread.records + ' · 告警与恢复 ' + v.unread.alerts)}
    </div>
  </div>
}

export default function DeviceOverview({ client }: Context) {
  const { memory } = useNavigation()
  const [filter, pick] = useState(memory.filters?.filter ?? '')
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [offset, move] = useState(memory.filters?.offset ?? 0)
  const { data, error, reload } = useQuery(client, 'deviceOverview', { filter, keyword, offset, summaryOnly: false })
  useListPosition(memory, !!data, { keyword, filter, offset })
  function select(key: string) {
    pick(key)
    move(0)
  }
  return <div className={s.stack}>
    <PageHeader title="设备总览" description="各项按本人当前授权分别统计。点击数字筛选设备，点击设备状态查看详情。"
      actions={<>
        <PageLink to="devices" />
        <PageLink to="telemetry" label="单台观测" />
        <PageLink to="inbox" />
        <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={reload}>刷新总览</Button>
      </>} />
    <Panel title="运行状态" extra={data && <span className={s.muted}>统计于 {new Date(data.at).toLocaleString('zh-CN')}</span>}>
      {data && <Summary data={data} filter={filter} select={select} />}
      <div className={s.muted}>仅统计可见项目，筛选和翻页不改变总数。未提供的维度可在有权访问的专项页核对。</div>
    </Panel>
    <Panel title="设备明细" extra={data && <span>符合条件 {data.matched} 台</span>}>
      <div className={s.actions}>
        <Input.Search aria-label="查找设备" placeholder="设备名称或节点编号" maxLength={128} allowClear
          defaultValue={keyword} onSearch={value => { search(value); move(0) }} className={css.search} />
        {filter && <Button onClick={() => select('')}>清除状态筛选</Button>}
      </div>
      {error ? <Alert type="error" showIcon title={error} action={<Button onClick={reload}>重试</Button>} /> :
        !data ? <LoadState state="loading" /> : <>
          {!data.items.length && <LoadState state="empty" />}
          {data.items.map(item => <DeviceRow key={item.nodeId} item={item} />)}
          {(!!offset || !!data.next) && <div className={s.actions}>
            <Button disabled={!offset} onClick={() => move(Math.max(0, offset - 30))}>上一页</Button>
            {data.items.length > 0 && <span>{offset + 1}–{offset + data.items.length} / {data.matched}</span>}
            <Button disabled={!data.next} onClick={() => move(data.next)}>下一页</Button>
          </div>}
        </>}
    </Panel>
  </div>
}
