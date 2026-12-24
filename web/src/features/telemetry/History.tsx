import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { fieldKey, fieldName } from '../../patterns/deviceFields'
import { LoadState, Panel, Status } from '../../ui'
import { ErrorLine, kinds, Pager, time, type Selection } from './common'
import s from '../../patterns/Fields.module.css'

const reasons: Record<string, string> = {
  order: '乱序', retained: '保留消息', history: '历史补报', stale: '到达时已过期', quality: '质量未达标',
}
const quality: Record<string, string> = { good: '良好', uncertain: '不确定', bad: '不良' }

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

export function Inbox({ client, id }: Selection) {
  const [before, jump] = useState(0)
  const { data, error, reload } = useQuery(client, 'noticesList', { nodeId: id, before })
  const action = useAction()
  function mark(key: string) {
    void action.run(async () => { await client.call('noticesRead', { id: key, nodeId: id }); reload() })
  }
  return <Panel title="本节点通知" extra={<Button onClick={reload}>刷新通知</Button>}>
    {action.error && <Alert type="error" title={action.error} />}
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
      {!data.items.length && <LoadState state="empty" />}
      {data.items.map(v => <div className={s.row} key={v.id}>
        <div className={s.grow}>
          <strong>{kinds[v.kind] ?? v.kind}</strong> · {v.field}
          <div className={s.muted}>{time(v.at)} · 事件 {v.eventId}</div>
        </div>
        {v.readAt ? <Status>已读 · {time(v.readAt)}</Status> :
          <Button disabled={action.busy} onClick={() => mark(v.id)}>标为已读</Button>}
      </div>)}
      <Pager before={before} next={data.next} jump={jump} />
    </>}
  </Panel>
}
