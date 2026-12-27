import { useState } from 'react'
import { Alert, Button, Checkbox, Select } from 'antd'
import { ReviewFollow } from './Subscriptions'
import WindowEditor from './WindowEditor'
import AlarmSnapshot from './AlarmSnapshot'
import { useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import CopyableID from '../../patterns/CopyableID'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel, Status } from '../../ui'
import { ErrorLine, kinds, Pager, time, type Selection } from './common'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  waiting: '等候新样本', normal: '正常', disabled: '未启用', changed: '节点已变更',
  active: '告警中', pending: '持续计时中', stale: '已过期，暂停判断',
}

function Feed({ node, field }: { node: Selection; field: string }) {
  const [before, jump] = useState(0)
  const [mine, filter] = useState(false)
  const { params, replaceQuery } = useNavigation()
  const event = params.get('field') === field && params.getAll('event').length === 1 ? params.get('event') : undefined
  const { data, error, reload } = useQuery(node.client, 'eventFeed', { nodeId: node.id, field, before, mine,
    eventIds: event ? [event] : undefined })
  return <Panel title="告警与事件记录" extra={<Button onClick={reload}>刷新记录</Button>}>
    {event && <div className={s.actions}>
      <span>已定位到一条历史事件</span>
      <Button onClick={() => replaceQuery(q => q.delete('event'))}>显示全部事件</Button>
    </div>}
    {node.rights.includes('events.subscribe') && <Checkbox checked={mine}
      onChange={e => { filter(e.target.checked); jump(0) }}>仅看我的订阅</Checkbox>}
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
      {!data.items.length && <LoadState state="empty" />}
      {data.items.map(v => <div key={v.id} className={s.row}>
        <div className={s.grow}>
          <strong>{kinds[v.kind] ?? v.kind}</strong> · {time(v.at)}
          <AlarmSnapshot event={v} />
          <div className={s.muted}>采样 {time(v.sampledAt)} · 事件 <CopyableID value={v.id} label="复制事件编号" /></div>
          {v.cycle && <div>周期 <CopyableID value={v.cycle} label="复制周期编号" /></div>}
        </div>
        <pre className={s.wrap}>{v.valueJson}</pre>
      </div>)}
      <Pager before={before} next={data.next} jump={jump} />
    </>}
  </Panel>
}

export default function Journal(node: Selection & { name?: string }) {
  const { data, error, reload } = useQuery(node.client, 'eventBoard', { id: node.id })
  const { params } = useNavigation()
  const [choice, choose] = useState(params.get('field') ?? '')
  const [removing, remove] = useState(false)
  const [editing, edit] = useState<string>()
  const action = useAction()
  if (error) return <ErrorLine error={error} retry={reload} />
  if (!data) return <LoadState state="loading" />
  if (!data.fields.length) return <Alert type="info" title="当前设备没有可见的订阅字段，请核对属性或事件读取权限。" />
  const field = choice ? data.fields.find(value => value === choice) : data.fields[0]
  const picker = <label className={s.field}>订阅字段<Select aria-label="订阅字段" placeholder="选择字段" value={field}
    options={data.fields.map(value => ({ value, label: value }))} disabled={action.busy}
    onChange={v => { action.clear(); choose(v) }} /></label>
  if (!field) return <Panel><div className={s.stack}>
    <Alert type="warning" title="原告警字段不可用，请重新选择。" />
    {picker}
  </div></Panel>
  const kind = field.split('.')[0]
  const name = field.slice(field.indexOf('.') + 1)
  const status = data.windows.find(v => v.policy.key === name)
  const sub = data.follows.find(v => v.field === field)
  function follow(selected: string) {
    void action.run(async () => {
      try {
        await node.client.call('eventFollow', { nodeId: node.id, nodeRevision: node.revision, field: selected,
          enabled: !sub?.enabled, revision: sub?.revision ?? 0 })
      } finally {
        remove(false)
        reload()
      }
    })
  }
  return <>
    <Panel>
      <div className={s.stack}>
        {picker}
        <div className={s.actions}>
          {node.rights.includes('events.subscribe') && <Button loading={action.busy} onClick={() => sub?.enabled ? remove(true) : follow(field)}>
            {sub?.enabled ? '取消订阅' : '订阅此字段'}</Button>}
          <span className={s.muted}>订阅从保存后生效。已开启站内通知且具有相应权限时，可在收件箱查看。</span>
        </div>
        {removing && sub?.enabled && <ReviewFollow item={{ name: node.name ?? node.id, follow: sub, state: 'active' }}
          renew={false} busy={action.busy} close={() => remove(false)} confirm={() => follow(field)} />}
        {kind === 'property' && <div className={s.row}>
          <div className={s.grow}>
            <strong>告警窗口</strong> <Status tone={status?.active ? 'danger' : 'neutral'}>
              {status ? labels[status.state] ?? status.state : '未配置'}</Status>
            {status && <div>高于 {status.policy.above} 满 {status.policy.seconds} 秒 · 低于 {status.policy.below} 恢复</div>}
            {!!status?.since && <div className={s.muted}>开始于 {time(status.since)}</div>}
          </div>
          <Button onClick={reload}>刷新窗口</Button>
          {node.rights.includes('events.manage') && <Button onClick={() => edit(field)}>设置告警窗口</Button>}
        </div>}
        {editing === field && <WindowEditor key={field} node={node} status={status} name={name}
          close={refresh => { edit(undefined); if (refresh) reload() }} />}
        {action.error && <Alert type="error" title={action.error} />}
      </div>
    </Panel>
    <Feed key={field} node={node} field={field} />
  </>
}
