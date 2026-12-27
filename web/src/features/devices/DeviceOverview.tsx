import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { DeviceOverview as Snapshot, DeviceOverviewItem } from '../../api/generated'
import { states } from '../../patterns/deviceSession'
import { NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import NextStep from '../../patterns/NextStep'
import { useDeviceOverview } from './useDeviceOverview'
import DeviceSections from './DeviceSections'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import s from '../../patterns/Fields.module.css'
import css from './DeviceOverview.module.css'

const health: Record<string, string> = { online: '在线', offline: '离线', disconnected: '已断开' }
const readings: Record<string, string> = { fresh: '读数正常', stale: '读数过期', waiting: '等待本次首报', never: '从未采样', none: '未定义属性' }

function Summary({ data, filter, select, expanded }: {
  data: Snapshot; filter: string; select: (key: string) => void; expanded: boolean
}) {
  const { access, inbox, subscriptions, activeAlerts } = data
  function stat(key: string, label: string, count: number, unit = '台', warn = false) {
    return <button key={key} type="button" aria-pressed={filter === key} onClick={() => select(key === filter ? '' : key)}
      data-warn={warn && count > 0}><span>{label}</span><span className={css.value}><b>{count}</b> {unit}</span></button>
  }
  return <div className={css.summary} role="group" aria-label="按状态筛选设备">
    {stat('', '全部设备', data.devices)}
    {data.abnormal != null && stat('abnormal', '异常设备', data.abnormal, '台', true)}
    {access && stat('pending', '待接入', access.pending, '台', true)}
    {access && stat('online', '在线', access.online)}
    {data.readings && stat('stale', '读数过期', data.readings.stale, '台', true)}
    {inbox && stat('alerts', '未读告警与恢复', inbox.alerts, '条 · ' + inbox.alertDevices + ' 台', true)}
    {expanded && <>
      {access && <>
        {stat('active', '已准入', access.active)}
        {stat('offline', '离线', access.offline, '台', true)}
        {stat('disconnected', '已断开', access.disconnected, '台', true)}
        {stat('inactive', '已暂停或停用', access.inactive)}
      </>}
      {data.readings && <>
        {stat('waiting', '等待本次首报', data.readings.waiting)}
        {stat('never', '从未采样', data.readings.never)}
        {stat('fresh', '读数正常', data.readings.fresh)}
      </>}
      {inbox && stat('unread', '未读记录', inbox.records, '条 · ' + inbox.devices + ' 台')}
      {activeAlerts != null && stat('activeAlerts', '当前告警', activeAlerts, '项', true)}
      {subscriptions != null && stat('subscriptions', '生效的订阅', subscriptions, '项')}
    </>}
  </div>
}

function Signal({ item: v }: { item: DeviceOverviewItem }) {
  if (v.lastReportedAt == null) return <span className={s.muted}>最后上报 · 暂不可见</span>
  return <span className={s.muted}>最后上报 · {v.lastReportedAt ?
    <time dateTime={new Date(v.lastReportedAt).toISOString()}>{new Date(v.lastReportedAt).toLocaleString('zh-CN', { hour12: false })}</time> :
    v.freshness === 'waiting' ? '等待本次首报' : '暂无有效上报'}</span>
}

function Destinations({ item: v }: { item: DeviceOverviewItem }) {
  const node = v.nodeId
  function observation(panel: string, label: string) {
    return <PageLink to="telemetry" params={{ node, panel }} label={label} />
  }
  const active = v.activeAlerts != null && '告警 ' + v.activeAlerts
  const following = v.subscriptions != null && '订阅 ' + v.subscriptions
  return <div className={s.actions}>
    {v.state && <PageLink to="devices" params={{ node }} label={[states[v.state], v.connection && health[v.connection]].filter(Boolean).join(' · ')} />}
    {v.freshness && observation('actual', readings[v.freshness] ?? '查看读数')}
    {!v.freshness && v.events && observation('raw', '查看事件')}
    {v.canReadActions && <PageLink to="actions" params={{ node }} label="单台动作" />}
    {v.canReadAlarms && observation('feed', [active, following].filter(Boolean).join(' · ') || '查看告警')}
    {v.unread && observation('inbox', '未读 ' + v.unread.records + ' · 告警与恢复 ' + v.unread.alerts)}
    {v.canReadNode && <NodeLink to="nodes" node={node} label="节点详情" />}
  </div>
}

type Picked = { id: string; revision: number }

function DeviceRow({ item, selected, toggle }: {
  item: DeviceOverviewItem; selected: Picked[]; toggle?: (v: DeviceOverviewItem) => void
}) {
  const checked = selected.some(m => m.id === item.nodeId)
  return <article className={css.device} data-list-row={item.nodeId}>
    <div className={css.identity}>
      <div className={css.name}>
        {toggle && !!item.selectionRevision && <Checkbox aria-label={'选择设备 ' + item.name} checked={checked}
          disabled={!checked && selected.length >= 500} onChange={() => toggle(item)} />}
        {item.name && <PageLink to="device-overview" params={{ node: item.nodeId }} label={item.name} />}
      </div>
      <div className={s.code}>{item.nodeId}</div>
      {item.name && <Signal item={item} />}
    </div>
    <Destinations item={item} />
  </article>
}

function DeviceDetail({ context, node }: { context: Context; node: string }) {
  const { hasReturn } = useNavigation()
  const { data, error, reload } = useDeviceOverview(context, { nodeId: node, keyword: '', filter: '', offset: 0, summaryOnly: false })
  const item = data?.items.find(v => v.nodeId === node)
  return <div className={s.stack}>
    <PageHeader title="设备概况" actions={<>
      {!hasReturn && <PageLink to="device-overview" label="返回设备列表" />}
      <Button onClick={reload}>刷新设备</Button>
    </>} />
    {error ? <NextStep kind="error" message={error} retry={reload} /> : !data ? <LoadState state="loading" /> :
      !item?.name ? <NextStep kind="readonly" message="设备不可用或读取权限已变更，请返回设备总览重新选择。"
        action={<PageLink to="device-overview" />} /> : <>
        <DeviceSections active="device-overview" item={item} />
        <Panel title="当前状态">
          <div className={s.stack}>
            <Signal item={item} />
            <span className={s.muted}>仅统计本次连接中可见的有效上报。存档、过期补传和旧连接不刷新上报时间。</span>
            <Destinations item={item} />
          </div>
        </Panel>
      </>}
  </div>
}

export default function DeviceOverview(props: Context) {
  const { params } = useNavigation()
  const targets = params.getAll('node')
  if (!targets.length) return <Directory {...props} />
  if (targets.length !== 1 || !targets[0] || targets[0].trim() !== targets[0]) return <NextStep kind="required"
    message="设备链接不明确，请重新选择。" action={<PageLink to="device-overview" />} />
  return <DeviceDetail context={props} node={targets[0]} />
}

function Directory(props: Context) {
  const { memory, workspace, links, navigate } = useNavigation()
  const batches = links.find(p => p.id === 'batches')
  const canPlan = !!batches && ['batches.run', 'nodes.read', 'nodes.manage', 'nodes.groups', 'actions.read', 'actions.run'].every(k => has(props.account, k))
  const saved = memory.filters
  const [selected, mark] = useState<Picked[]>(canPlan ? saved?.nodeSelection ?? [] : [])
  const [filter, pick] = useState(saved?.filter ?? '')
  const [connection, connect] = useState(saved?.devices?.connection ?? '')
  const [group, choose] = useState(saved?.devices?.group ?? '')
  const [expanded, expand] = useState(saved?.devices?.expanded ?? false)
  const [keyword, search] = useState(saved?.keyword ?? '')
  const [text, edit] = useState(keyword)
  const [offset, move] = useState(saved?.offset ?? 0)
  const { data, error, reload } = useDeviceOverview(props, { filter, keyword, connection, groupId: group, offset, summaryOnly: false })
  const whole = data?.groups?.find(g => g.id === group && g.targets)
  useListPosition(memory, !!data || !!error, { keyword, filter, offset, devices: { group, connection, expanded },
    nodeSelection: canPlan ? selected : [] })
  function toggle(v: DeviceOverviewItem) {
    const revision = v.selectionRevision
    if (!revision || !canPlan) return
    mark(old => old.some(m => m.id === v.nodeId) ? old.filter(m => m.id !== v.nodeId) :
      old.length >= 500 ? old : [...old, { id: v.nodeId, revision }])
  }
  function compose() {
    if (!batches || !canPlan || !selected.length || !data) return
    const token = crypto.getRandomValues(new Uint32Array(4)).join('-')
    workspace.batchSelection = { token, members: selected }
    navigate(batches.href + '?' + new URLSearchParams({ view: 'compose', selection: token }))
  }
  function select(key: string) {
    pick(key)
    if (['online', 'offline', 'disconnected'].includes(key)) connect('')
    move(0)
  }
  function clear() {
    edit(''); search(''); choose(''); connect(''); select('')
  }
  const filtered = !!(filter || keyword || group || connection || offset)
  return <div className={s.stack}>
    <PageHeader title="设备总览" description="按设备查看接入、上报、告警和操作记录。"
      actions={<>
        {has(props.account, 'nodes.create') && <PageLink to="nodes" params={{ register: 'device' }} label="新增接入" />}
        {expanded && <>
          <PageLink to="devices" />
          <PageLink to="telemetry" label="单台观测" />
          <PageLink to="inbox" />
          <PageLink to="batches" params={{ view: 'history' }} label="群控记录" />
        </>}
        <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={reload}>刷新总览</Button>
      </>} />
    {data && <Panel title="运行状态" extra={<Button aria-expanded={expanded} size="small" onClick={() => expand(!expanded)}>
      {expanded ? '收起指标' : '更多指标'}</Button>}>
      <Summary data={data} filter={filter} select={select} expanded={expanded} />
      {(expanded || filter === 'abnormal') && <div className={s.muted}>
        统计于 {new Date(data.at).toLocaleString('zh-CN')} · 按权限统计，筛选不改变总量。异常含离线、断开、读数过期和当前告警，同一台只计一次。
      </div>}
    </Panel>}
    <Panel title="设备明细" extra={data && <span>符合条件 {data.matched} 台</span>}>
      <div className={s.actions}>
        <Input.Search aria-label="查找设备" placeholder="设备名称或节点编号" maxLength={128} allowClear
          value={text} onChange={e => edit(e.target.value)} onSearch={value => { search(value); move(0) }} className={css.search} />
        {!!data?.groups?.length && <Select aria-label="筛选设备分组" className={css.select} allowClear
          placeholder="全部分组" value={group || undefined} showSearch={{ optionFilterProp: 'label' }}
          options={data.groups.map(g => ({ label: g.name + ' · ' + g.id, value: g.id }))}
          onChange={value => { choose(value ?? ''); move(0) }} />}
        {data?.access && <Select aria-label="筛选连接状态" className={css.select} allowClear
          placeholder="全部连接状态" value={connection || undefined} options={Object.entries(health).map(([value, label]) => ({ value, label }))}
          onChange={value => { connect(value ?? ''); if (['online', 'offline', 'disconnected'].includes(filter)) pick(''); move(0) }} />}
        {filter && <Button onClick={() => select('')}>清除状态筛选</Button>}
        {filtered && <Button onClick={clear}>重置筛选</Button>}
      </div>
      {error ? <Alert type="error" showIcon title={error} action={<Button onClick={reload}>重试</Button>} /> :
        !data ? <LoadState state="loading" /> : <>
          {!data.items.length && (filtered ? <NextStep kind="filtered" clear={clear} /> : <LoadState state="empty" />)}
          {canPlan && (!!selected.length || whole) && <div className={s.note} data-list-row="batch-selection">
            <div className={s.actions}>
              {!!selected.length && <>
                <Button type="primary" onClick={compose}>按勾选编排 · {selected.length} 台</Button>
                <Button onClick={() => mark([])}>清空勾选</Button>
              </>}
              {whole && !selected.length && <PageLink to="batches" label={'按整组编排 · ' + whole.targets + ' 台'}
                params={{ group: whole.id, revision: String(whole.revision) }} />}
            </div>
            <span>{selected.length ? '跨页保留勾选。只核对已勾选的设备，筛选不改变目标。' :
              '包含该组全部设备，不受当前分页或状态筛选限制。只控制部分设备时请逐台勾选。'}</span>
          </div>}
          {data.items.map(item => <DeviceRow key={item.nodeId} item={item}
            selected={selected} toggle={canPlan ? toggle : undefined} />)}
          {(!!offset || !!data.next) && <div className={s.actions}>
            <Button disabled={!offset} onClick={() => move(Math.max(0, offset - 30))}>上一页</Button>
            {data.items.length > 0 && <span>{offset + 1}–{offset + data.items.length} / {data.matched}</span>}
            <Button disabled={!data.next} onClick={() => move(data.next)}>下一页</Button>
          </div>}
        </>}
    </Panel>
  </div>
}
