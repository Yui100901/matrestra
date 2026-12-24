import { useState } from 'react'
import { Button, Select } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Context } from '../account/Workspace'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel } from '../../ui'
import { ErrorLine, type Selection } from './common'
import Properties from './Properties'
import { History, Inbox } from './History'
import Journal from './Journal'
import s from '../../patterns/Fields.module.css'

function Views(props: Selection & { epoch: number }) {
  const [active, select] = useState('')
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
        aria-pressed={view === v.id} onClick={() => select(v.id)}>{v.label}</Button>)}
    </nav>
    {view === 'actual' && <Properties key={props.epoch} {...props} />}
    {(view === 'history' || view === 'raw') && <History key={view + props.epoch} {...props} events={view === 'raw'} />}
    {view === 'feed' && <Journal key={props.epoch} {...props} />}
    {view === 'inbox' && <Inbox key={props.epoch} {...props} />}
  </>
}

export default function Telemetry({ client, account }: Context) {
  const canList = account.scoped.some(v => v === 'telemetry.read' || v === 'telemetry.events')
  const caps = useRead(client, 'capabilities')
  const list = useRead(client, 'telemetryNodes', canList)
  const [selected, select] = useState('')
  const [epoch, reset] = useState(0)
  const choices = new Map<string, Selection & { name: string }>()
  const names = new Map(list.data?.map(n => [n.id, n]))
  for (const v of caps.data?.objects ?? []) {
    if (!['telemetry', 'events', 'notices'].includes(v.module)) continue
    const node = names.get(v.id)
    const item = choices.get(v.id) ?? { id: v.id, name: node?.name || v.id, revision: node?.revision ?? v.revision, rights: [], client }
    item.rights.push(...v.actions)
    choices.set(v.id, item)
  }
  const available = [...choices.values()].filter(v => v.rights.includes('notices.read') ||
    names.has(v.id) && (v.rights.includes('telemetry.read') || v.rights.includes('telemetry.events')))
  const chosen = selected ? available.find(v => v.id === selected) : available[0]
  async function refresh() {
    await Promise.all([caps.reload(), list.reload()])
    reset(n => n + 1)
  }
  const error = list.error || caps.error
  return <div className={s.stack}>
    <PageHeader title="设备观测" description="按节点核对设备回报、期望值和告警。"
      actions={<Button icon={<ReloadOutlined />} onClick={() => void refresh()}>刷新观测</Button>} />
    {error ? <ErrorLine error={error} retry={refresh} /> : !caps.data || canList && !list.data ? <LoadState state="loading" />
      : !available.length ? <LoadState state="empty" /> : <>
        <Panel>
          <label className={s.field}>观测节点<Select aria-label="观测节点" showSearch={{ optionFilterProp: 'label' }}
            value={chosen?.id} placeholder="选择节点" onChange={select}
            options={available.map(v => ({ value: v.id, label: v.name === v.id ? v.id : v.name + ' · ' + v.id }))} /></label>
        </Panel>
        {chosen && <Views key={chosen.id} epoch={epoch} {...chosen} />}
      </>}
  </div>
}
