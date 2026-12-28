import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber } from 'antd'
import type { Client } from '../../api/client'
import type { ExternalJobResult, ExternalJobScope } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { Details } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { useQuery } from '../../patterns/useQuery'
import { type ExternalReview, jobRef, stamp } from './ExternalJobDetails'
import s from '../../patterns/Fields.module.css'

export function ExternalJobEditor({ client, scope, review, cancel }: {
  client: Client; scope: ExternalJobScope; review: (v: ExternalReview) => void; cancel: () => void
}) {
  const [requestId] = useState(newRequestId)
  const [name, setName] = useState('')
  const [cron, expression] = useState('0 2 * * *')
  const [zone, timeZone] = useState('Asia/Shanghai')
  const [grace, minutes] = useState<number | null>(30)
  const [subscribe, change] = useState(true)
  const input = { ...scope, cron: cron.trim(), timeZone: zone.trim(), graceMinutes: grace ?? 0 }
  const valid = !!input.cron && !!input.timeZone && grace !== null && Number.isInteger(grace) && grace >= 0 && grace <= 10080
  const times = useQuery(client, 'externalJobPreview', input, valid)
  const next = times.data?.slots[0]
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>作业名称
        <Input value={name} maxLength={120} placeholder="例如，每日备份" onChange={e => setName(e.target.value)} />
      </label>
      <label className={s.field}>计划完成时间（五段 Cron）
        <Input value={cron} maxLength={128} onChange={e => expression(e.target.value)} />
      </label>
      <label className={s.field}>时区
        <Input value={zone} maxLength={128} onChange={e => timeZone(e.target.value)} />
      </label>
      <label className={s.field}>宽限分钟数
        <InputNumber min={0} max={10080} precision={0} value={grace} onChange={minutes} />
      </label>
    </div>
    {times.error && <Alert type="error" title={times.error} description="请检查分、时、日、月、星期及 IANA 时区。" />}
    {times.data && <div className={s.note}>
      <strong>未来三次计划 · {input.timeZone}</strong>
      {times.data.slots.map(v => <div key={v}>计划 {stamp(v, input.timeZone)} · 截止 {stamp(v + input.graceMinutes * 60000, input.timeZone)}</div>)}
    </div>}
    <Checkbox checked={subscribe} onChange={e => change(e.target.checked)}>订阅失败、逾期和恢复提醒</Checkbox>
    <div className={s.actions}>
      <Button type="primary" disabled={!name.trim() || !next} onClick={() => review({
        next, change: { ...input, requestId, name: name.trim(), subscribe, id: '', revision: 0, action: 'create' },
      })}>核对登记</Button>
      <Button onClick={cancel}>取消登记</Button>
      <Button onClick={times.reload}>重新预览</Button>
    </div>
  </div>
}

const operations: Record<string, [string, string]> = {
  create: ['登记外部作业', '将从下次计划开始检查回执。请立即保存只显示一次的凭据。'],
  pause: ['暂停监测', '停止接收回执并结束所有等待中的周期。恢复后从新的计划开始。'],
  resume: ['恢复监测', '从下次计划重新检查回执。请确认外部脚本已配置有效凭据。'],
  rotate: ['轮换凭据', '原凭据将立即失效。请保存新凭据并更新外部脚本。'],
  revoke: ['撤销凭据', '所有使用此凭据的上报都会失效。监测仍按当前设置运行，如需停用请同时暂停监测。'],
  assign: ['确认回执归属', '回执只能归入一次。归入后可能更新周期状态并向订阅者发送提醒。'],
}

export function ExternalJobReview({ client, plan, close, applied }: {
  client: Client; plan: ExternalReview; close: () => void; applied: (v: ExternalJobResult) => void
}) {
  const { change, job, receipt, cycle, next } = plan
  const [title, danger] = operations[change.action]!
  const zone = job?.timeZone ?? change.timeZone!
  async function unchanged() {
    if (next) {
      const { projectId, service, serviceRevision, cron, timeZone, graceMinutes } = change
      const current = await client.call('externalJobPreview', {
        projectId, service, serviceRevision, cron: cron!, timeZone: timeZone!, graceMinutes: graceMinutes!,
      })
      return current.slots[0] === next
    }
    if (job && cycle && receipt) {
      const current = await client.call('externalJobHistory', jobRef(job))
      return current.cycles.some(v => v.due === cycle.due && v.state === cycle.state) &&
        current.receipts.some(v => v.id === receipt.id && !v.due)
    }
    return true
  }
  return <Sensitive client={client} title={title} danger={danger} close={close} unchanged={unchanged}
    acknowledge={() => client.call('externalJobReview', change)}
    submit={async token => applied(await client.call('externalJobApply', { change, token }))}>
    <Details values={[
      ['服务', change.service], ['作业', job?.name ?? change.name], ['时区', zone],
      ['计划', job?.cron ?? change.cron], ['宽限', (job?.graceMinutes ?? change.graceMinutes) + ' 分钟'],
    ]} />
    {!!next && <Details values={[['首次计划', stamp(next, zone)], ['个人提醒', change.subscribe ? '订阅' : '不订阅']]} />}
    {receipt && cycle && <Details values={[
      ['回执', receipt.runId || receipt.id], ['执行结果', receipt.result === 'success' ? '成功' : '失败'],
      ['收到时间', stamp(receipt.receivedAt, zone)], ['归入周期', stamp(cycle.due, zone)],
      ['摘要', receipt.summary || '—'],
    ]} />}
  </Sensitive>
}
