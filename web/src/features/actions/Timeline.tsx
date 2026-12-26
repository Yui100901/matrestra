import type { DeviceAction } from '../../api/generated'
import { Status } from '../../ui'
import { stamp } from '../telemetry/common'
import s from '../../patterns/Fields.module.css'
import css from './Timeline.module.css'

export const time = (at: number) => at ? new Date(at).toLocaleString('zh-CN', { hour12: false }) : '—'
const states: Record<string, string> = {
  queued: '等待投递', sent: '等待回执', received: '等待结果', failed: '执行失败', succeeded: '执行成功',
  blocked: '未发出', cancelled: '已取消', unknown: '结果不明',
}
const reasons: Record<string, string> = {
  offline: '设备不在线', denied: '授权失效', route: '路由不可用', changed: '预检条件已变化', invalid: '参数不再有效',
  license: '许可或席位不可用', timeout: '超过截止时间', transport: '发送后连接中断', disabled: '模块已停用',
  unsent: '未能送出', restored: '恢复后待核对',
}
const confirmations: Record<string, string> = {
  none: '无需确认', pending: '状态待确认', superseded: '已有后续操作', confirmed: '回报已确认',
}
const findings: Record<string, string> = { executed: '人工确认已执行', not_executed: '人工确认未执行' }

export default function Timeline({ item: v }: { item: DeviceAction }) {
  const delivered = v.receivedAt > 0
  const complete = v.state === 'succeeded'
  const uncertain = v.state === 'unknown'
  const failed = ['failed', 'blocked', 'cancelled'].includes(v.state)
  const route = v.preview.intent.endpointId ? v.preview.route : '终端拉取'
  return <div className={css.timeline}>
    <div className={css.stages}>
      <div><strong>受理</strong><Status tone="success">已受理</Status><small>{stamp(v.acceptedAt)}</small></div>
      <div><strong>投递</strong><Status tone={delivered ? 'success' : v.sentAt ? 'warning' : 'neutral'}>
        {delivered ? '已送达' : v.sentAt ? '已发送' : v.state === 'queued' ? '排队中' : '未发送'}</Status>
        <small>{v.receivedAt || v.sentAt ? stamp(v.receivedAt || v.sentAt) : route}</small></div>
      <div><strong>执行</strong><Status tone={complete ? 'success' : failed ? 'danger' : uncertain ? 'warning' : 'neutral'}>
        {states[v.state] ?? v.state}</Status><small>{v.finishedAt ? stamp(v.finishedAt) : '截止 ' + stamp(v.deadline)}</small></div>
      <div><strong>状态确认</strong>
        <Status tone={v.confirmation === 'confirmed' ? 'success' : complete && v.confirmation === 'pending' ? 'warning' : 'neutral'}>
          {failed || uncertain ? '—' : !complete && v.confirmation === 'pending' ? '等待执行' : confirmations[v.confirmation]}</Status>
        <small>{v.confirmedAt ? stamp(v.confirmedAt) : v.preview.confirm || '—'}</small></div>
    </div>
    {v.reason && <span>{reasons[v.reason] ?? v.reason}</span>}
    {uncertain && <div className={s.note}>{v.finding ? findings[v.finding] + ' · ' + stamp(v.checkedAt) :
      '请先核实设备日志和实际状态。系统不会自动重发，在核对前同一节点不能接收新动作。'}
      {v.lateAt > 0 && <div>迟到回执 · {states[v.lateOutcome]} · {stamp(v.lateAt)}</div>}
    </div>}
    <details>
      <summary>投递与回执详情</summary>
      <div>发送 {stamp(v.sentAt)} · 送达 {stamp(v.receivedAt)}</div>
      <div className={s.code}>来源 {v.source} · 成员 {v.actor}{v.parent && ' · 上级调用 ' + v.parent}</div>
      <div>节点修订 {v.preview.intent.nodeRevision} · 能力 v{v.preview.intent.capability} · {v.preview.channel.toUpperCase()} · {route} · 代次 {v.preview.generation}</div>
      <div className={s.code}>尝试 {v.attempts} 次{v.attempt && ' · ' + v.attempt}</div>
      <pre className={s.wrap}>输入 {v.preview.intent.inputsJson}</pre>
      {v.outputsJson && <pre className={s.wrap}>输出 {v.outputsJson}</pre>}
      {v.readingId && <div className={s.code}>确认样本 {v.readingId}</div>}
      {v.checkedBy && <div className={s.code}>核对成员 {v.checkedBy}</div>}
    </details>
  </div>
}
