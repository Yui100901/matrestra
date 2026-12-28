import { useLayoutEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import { ReloadOutlined } from '@ant-design/icons'
import type { Context } from '../account/Workspace'
import DeviceSections from '../devices/DeviceSections'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel } from '../../ui'
import { ErrorLine, type Selection } from './common'
import Properties from './Properties'
import { History, Inbox } from './History'
import Journal from './Journal'
import Comparison from './Comparison'
import Recovery from './Recovery'
import s from '../../patterns/Fields.module.css'

function Views(props: Selection & { epoch: number }) {
  const { params, replaceQuery, node } = useNavigation()
  const [active, select] = useState(params.get('panel') ?? '')
  const can = (point: string) => props.rights.includes(point)
  const tabs = [
    { id: 'actual', label: '实际与期望', show: can('telemetry.read') },
    { id: 'history', label: '历史样本', show: can('telemetry.history') },
    { id: 'raw', label: '设备事件', show: can('telemetry.events') },
    { id: 'feed', label: '告警与订阅', show: can('events.read') && (can('telemetry.read') || can('telemetry.events')) },
    { id: 'inbox', label: '站内通知', show: can('notices.read') },
  ].filter(v => v.show)
  const view = tabs.find(v => v.id === active)?.id ?? tabs[0]?.id
  return <>
    <nav className={s.actions} aria-label="观测内容">
      {tabs.map(v => <Button key={v.id} type={view === v.id ? 'primary' : 'default'}
        aria-pressed={view === v.id} onClick={() => {
          select(v.id)
          if (node && !params.has('subscribe')) replaceQuery(q => {
            q.set('panel', v.id)
            if (v.id !== 'feed') { q.delete('field'); q.delete('event') }
          })
        }}>{v.label}</Button>)}
    </nav>
    {view === 'actual' && <Properties key={props.epoch} {...props} />}
    {(view === 'history' || view === 'raw') && <History key={view + props.epoch} {...props} events={view === 'raw'} />}
    {view === 'feed' && <Journal key={props.epoch} {...props} />}
    {view === 'inbox' && <Inbox key={props.epoch} {...props} />}
  </>
}

export default function Telemetry({ client, account }: Context) {
  const canList = account.scoped.some(v => v === 'telemetry.read' || v === 'telemetry.events')
  const scope = JSON.stringify(account.scoped)
  const caps = useRead(client, 'capabilities', true, scope)
  const list = useRead(client, 'telemetryNodes', canList, scope)
  const { node: selected, selectNode, workspace, params, navigate, replaceQuery } = useNavigation()
  const feed = params.get('panel') === 'feed'
  const subscribing = feed && params.get('subscribe') === '1'
  const recovering = params.get('recover') === '1'
  const directed = feed || params.get('panel') === 'inbox' || recovering
  const [epoch, reset] = useState(0)
  const [comparing, compare] = useState(() => !directed && !selected && !!workspace.comparison?.open)
  const [denied, block] = useState(false)
  useLayoutEffect(() => {
    if (denied) delete workspace.comparison
    else if (workspace.comparison && !directed) workspace.comparison.open = comparing
  }, [workspace, comparing, denied, directed])
  const choices = new Map<string, Selection & { name: string }>()
  const names = new Map(list.data?.map(n => [n.id, n]))
  for (const v of caps.data?.objects ?? []) {
    if (!['telemetry', 'events', 'notices'].includes(v.module)) continue
    const node = names.get(v.id)
    const item = choices.get(v.id) ?? { id: v.id, name: node?.name || v.id, revision: node?.revision ?? v.revision, rights: [], client }
    item.rights.push(...v.actions)
    choices.set(v.id, item)
  }
  const available = [...choices.values()].filter(v => {
    const readable = names.has(v.id) && (v.rights.includes('telemetry.read') || v.rights.includes('telemetry.events'))
    if (feed) return readable && v.rights.includes('events.read') && (!subscribing || v.rights.includes('events.subscribe'))
    return readable || v.rights.includes('notices.read')
  })
  // Revalidate a deliberate single-node choice in this space. A comparison
  // baseline or the first visible row is not a subscription target.
  const ids = params.getAll('node')
  const target = subscribing && !ids.length ? workspace.observationNode : selected
  const chosen = feed || selected
    ? available.find(v => ids.length <= 1 && v.id === target)
    : available.find(v => v.rights.includes('telemetry.read')) ?? available[0]
  useLayoutEffect(() => {
    if (!chosen || comparing) return
    if (selected) workspace.observationNode = chosen.id
    if (subscribing && !selected) replaceQuery(query => query.set('node', chosen.id))
  }, [workspace, selected, chosen?.id, comparing, subscribing, replaceQuery])
  function choose(id: string) {
    if (!feed) return selectNode(id)
    const next = new URLSearchParams({ panel: 'feed', node: id })
    if (subscribing) next.set('subscribe', '1')
    navigate('/console/telemetry?' + next, true)
  }
  const peers = available.filter(v => v.rights.includes('telemetry.history'))
  const actions = new Set(caps.data?.objects.filter(v => v.module === 'actions' && v.actions.includes('actions.read')).map(v => v.id))
  const canAct = chosen && caps.data?.objects.some(v => v.module === 'actions' && v.id === chosen.id && v.actions.includes('actions.read'))
  async function refresh() {
    await Promise.all([caps.reload(), list.reload()])
    block(false)
    reset(n => n + 1)
  }
  const error = list.error || caps.error
  return <div className={s.stack}>
    <PageHeader title="设备观测" description="选择节点查看实际与期望属性、历史样本和设备事件。在「告警与订阅」设置窗口、订阅字段，在「站内通知」处理本节点消息。"
      actions={<>
        <PageLink to="device-overview" />
        {!subscribing && !denied && (peers.length > 0 || comparing) && <Button type={comparing ? 'default' : 'primary'} onClick={() => compare(!comparing)}>
          {comparing ? '返回单台观测' : '多设备对比'}</Button>}
        {(!comparing || denied || error) && <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={() => void refresh()}>刷新观测</Button>}
      </>} />
    {!denied && !error && caps.data && list.data && !comparing && (!directed || recovering) &&
      account.scoped.includes('events.read') && (account.scoped.includes('events.manage') || account.scoped.includes('events.subscribe')) &&
      <Recovery key={scope + ':' + epoch} client={client} direct={recovering} refresh={refresh} />}
    {denied ? <ErrorLine error="已清除对比数据。请检查所选设备的历史权限，再刷新观测。" retry={refresh} /> :
      error ? <ErrorLine error={error} retry={refresh} /> : !caps.data || canList && !list.data ? <LoadState state="loading" />
      : comparing ? <Comparison client={client} peers={peers} initial={chosen?.id} actions={actions} refresh={refresh} block={block} />
      : subscribing && !available.length ? <Alert type="info" showIcon title="暂无可订阅的设备"
        description="请向管理员申请同一设备的订阅、告警查看及属性或事件读取权限。" />
      : !available.length && !selected ? <LoadState state="empty" /> : <>
        {chosen && selected && !subscribing && <DeviceSections caps={caps.data} name={chosen.name}
          node={chosen.id} active={feed ? 'feed' : 'telemetry'} />}
        <Panel>
          <div className={s.stack}>
            <label className={s.field}>观测节点<Select aria-label="观测节点" showSearch={{ optionFilterProp: 'label' }}
              value={chosen?.id} placeholder="选择节点" onChange={choose}
              options={available.map(v => ({ value: v.id, label: v.name === v.id ? v.id : v.name + ' · ' + v.id }))} /></label>
            {subscribing && !chosen && !ids.length && <Alert type="info" showIcon title="请选择要订阅的设备。" />}
            {!chosen && (selected || feed && !!ids.length) && <Alert type="warning" showIcon
              title={subscribing ? '原节点不可用或无订阅权限，请重新选择' : '原节点不可用或无观测权限，请重新选择'} />}
            {chosen && caps.data?.objects.some(o => o.id === chosen.id && o.module === 'nodes' && o.actions.includes('nodes.read')) &&
              <NodeLink to="nodes" node={chosen.id} label="节点详情" />}
            {chosen && canAct && <div className={s.actions}><NodeLink to="actions" node={chosen.id} label="查看此设备的动作" /></div>}
          </div>
        </Panel>
        {chosen && <Views key={chosen.id + ':' + params.get('panel') + ':' + params.get('field')} epoch={epoch} {...chosen} />}
      </>}
  </div>
}
