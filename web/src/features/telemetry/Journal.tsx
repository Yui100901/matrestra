import { useState } from 'react'
import { Alert, Button, Checkbox, InputNumber, Modal, Select } from 'antd'
import type { Window as Policy, WindowStatus } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel, Status } from '../../ui'
import { ErrorLine, kinds, Pager, time, type Selection } from './common'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  waiting: '等候新样本', normal: '正常', disabled: '未启用', changed: '节点已变更',
  active: '告警中', pending: '持续计时中', stale: '已过期，暂停判断',
}

function Configure({ node, status, name, close, saved }: {
  node: Selection; status?: WindowStatus; name: string; close: () => void; saved: () => void
}) {
  const [rule, edit] = useState<Policy>({
    above: 30, below: 28, seconds: 60, revision: 0, enabled: true, ...status?.policy,
    key: name, nodeId: node.id, nodeRevision: node.revision,
  })
  const { run, error, busy } = useAction()
  useDraft(true)
  function submit() {
    void run(async () => { await node.client.call('eventWindow', rule); saved() })
  }
  return <Modal open title={'告警窗口 · ' + name} onOk={submit} okText="保存窗口" cancelText="取消"
    okButtonProps={{ disabled: rule.above <= rule.below || rule.seconds < 1 || rule.seconds > 86400 }}
    confirmLoading={busy} onCancel={close}>
    <div className={s.stack}>
      <p>连续高于上界满指定秒数后告警一次，低于下界后恢复。样本过期时暂停计时。保存后从下一次可信回报重新判断。</p>
      <div className={s.fields}>
        <label className={s.field}>上界<InputNumber aria-label="上界" value={rule.above}
          onChange={n => edit({ ...rule, above: n ?? 0 })} /></label>
        <label className={s.field}>下界<InputNumber aria-label="下界" value={rule.below}
          onChange={n => edit({ ...rule, below: n ?? 0 })} /></label>
        <label className={s.field}>持续秒数<InputNumber aria-label="持续秒数" min={1} max={86400} precision={0} value={rule.seconds}
          onChange={n => edit({ ...rule, seconds: n ?? 0 })} /></label>
      </div>
      {rule.above <= rule.below && <Alert type="warning" title="上界须大于下界" />}
      <Checkbox checked={rule.enabled} onChange={e => edit({ ...rule, enabled: e.target.checked })}>启用窗口</Checkbox>
      {error && <Alert type="error" title={error} />}
    </div>
  </Modal>
}

function Feed({ node, field }: { node: Selection; field: string }) {
  const [before, jump] = useState(0)
  const [mine, filter] = useState(false)
  const { data, error, reload } = useQuery(node.client, 'eventFeed', { nodeId: node.id, field, before, mine })
  return <Panel title="告警与事件记录" extra={<Button onClick={reload}>刷新记录</Button>}>
    {node.rights.includes('events.subscribe') && <Checkbox checked={mine}
      onChange={e => { filter(e.target.checked); jump(0) }}>仅看我的订阅</Checkbox>}
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
      {!data.items.length && <LoadState state="empty" />}
      {data.items.map(v => <div key={v.id} className={s.row}>
        <div className={s.grow}>
          <strong>{kinds[v.kind] ?? v.kind}</strong> · {time(v.at)}
          <div className={s.muted}>采样 {time(v.sampledAt)} · 事件 <CopyableID value={v.id} label="复制事件编号" /></div>
          {v.cycle && <div>周期 <CopyableID value={v.cycle} label="复制周期编号" /></div>}
        </div>
        <pre className={s.wrap}>{v.valueJson}</pre>
      </div>)}
      <Pager before={before} next={data.next} jump={jump} />
    </>}
  </Panel>
}

export default function Journal(node: Selection) {
  const { data, error, reload } = useQuery(node.client, 'eventBoard', { id: node.id })
  const { params } = useNavigation()
  const [choice, choose] = useState(params.get('field') ?? '')
  const [editing, edit] = useState(false)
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
  const [kind, name = ''] = field.split('.')
  const status = data.windows.find(v => v.policy.key === name)
  const sub = data.follows.find(v => v.field === field)
  function follow(selected: string) {
    void action.run(async () => {
      await node.client.call('eventFollow', { nodeId: node.id, nodeRevision: node.revision, field: selected,
        enabled: !sub?.enabled, revision: sub?.revision ?? 0 })
      reload()
    })
  }
  return <>
    <Panel>
      <div className={s.stack}>
        {picker}
        <div className={s.actions}>
          {node.rights.includes('events.subscribe') && <Button loading={action.busy} onClick={() => follow(field)}>
            {sub?.enabled ? '取消订阅' : '订阅此字段'}</Button>}
          <span className={s.muted}>订阅从保存后生效。已开启站内通知且具有相应权限时，可在收件箱查看。</span>
        </div>
        {kind === 'property' && <div className={s.row}>
          <div className={s.grow}>
            <strong>告警窗口</strong> <Status tone={status?.active ? 'danger' : 'neutral'}>
              {status ? labels[status.state] ?? status.state : '未配置'}</Status>
            {status && <div>高于 {status.policy.above} 满 {status.policy.seconds} 秒 · 低于 {status.policy.below} 恢复</div>}
            {!!status?.since && <div className={s.muted}>开始于 {time(status.since)}</div>}
          </div>
          <Button onClick={reload}>刷新窗口</Button>
          {node.rights.includes('events.manage') && <Button onClick={() => edit(true)}>设置告警窗口</Button>}
        </div>}
        {editing && <Configure node={node} status={status} name={name} close={() => edit(false)}
          saved={() => { edit(false); reload() }} />}
        {action.error && <Alert type="error" title={action.error} />}
      </div>
    </Panel>
    <Feed key={field} node={node} field={field} />
  </>
}
