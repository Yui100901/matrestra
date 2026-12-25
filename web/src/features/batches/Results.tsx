import { PageLink } from '../../patterns/Navigation'
import type { ActionNode, Batch, BatchCounts, BatchItem, BatchSummary } from '../../api/generated'
import { actionName, describeInputs } from '../../patterns/deviceFields'
import { Details } from '../../patterns/Review'
import { Status } from '../../ui'
import { time } from '../telemetry/common'
import s from '../../patterns/Fields.module.css'
import css from './Results.module.css'

const phases: Record<string, string> = {
  preview: '待确认', running: '执行中', paused: '已暂停', draining: '本批结束后暂停', stopping: '停止中', finished: '已结束',
  success: '全部执行成功', partial: '部分执行成功', failed: '执行失败', skipped: '全部跳过', unknown: '存在待核对项',
  revoked: '授权失效', manual: '手动暂停', between: '批间暂停', threshold: '已达失败阈值', stopped: '手动停止', disabled: '模块停用',
}
const states: Record<string, string> = {
  waiting: '等待批次', queued: '等待投递', sent: '已发送', received: '已送达',
  succeeded: '执行成功', failed: '执行失败', unknown: '待核对', skipped: '已跳过',
}
const reasons: Record<string, string> = {
  offline: '设备离线', denied: '缺少权限或授权已变化', invalid: '能力或参数不匹配', changed: '预检条件已变化',
  route: '指定路由不可用', busy: '已有在途或待核对动作', license: '缺少有效许可或席位', timeout: '已超过截止时间',
  parent: '群控已停止', transport: '发送后连接中断', unsent: '未能送达', restored: '恢复后待核对',
  pending: '状态待确认', confirmed: '回报已确认', none: '无需状态确认', superseded: '已有后续操作',
  executed: '人工确认已执行', not_executed: '人工确认未执行',
}
export function phase(v: BatchSummary) {
  return [phases[v.state], phases[v.reason]].filter(Boolean).join(' · ')
}

export function Totals({ counts: v }: { counts: BatchCounts }) {
  const values = { '总计': v.total, '待发': v.waiting, '在途': v.inFlight, '成功': v.succeeded,
    '失败': v.failed, '跳过': v.skipped, '待核对': v.unknown }
  return <div className={css.totals} aria-label="按冻结目标统计">{Object.entries(values).map(([key, count]) =>
    <div key={key} aria-label={key + ' ' + count}><span>{key}</span><strong>{count}</strong></div>)}</div>
}

function Target({ item: v, preview, route }: { item: BatchItem; preview: boolean; route?: string }) {
  const label = preview ? (v.wave ? '第 ' + v.wave + ' 批' : '预检排除') : states[v.state]
  return <article className={css.target} aria-label={v.nodeName}>
    <div className={s.actions}><strong>{v.nodeName}</strong>
      <Status tone={v.state === 'succeeded' ? 'success' : v.state === 'failed' ? 'danger'
        : ['unknown', 'skipped'].includes(v.state) ? 'warning' : 'neutral'}>{label}</Status></div>
    <div className={s.muted}>{v.sceneRole || '无场景角色'} · 节点修订 {v.nodeRevision} · 能力 v{v.capability}</div>
    {v.channel && <div>{v.channel.toUpperCase()} · 代次 {v.generation} · {route ? v.route + ' · ' + route : '终端拉取'}</div>}
    {v.risk && <div>{v.risk === 'high' ? '高风险' : '普通风险'} · {v.licensed ? '受限权益' : '无需许可'} · {v.retrySafe ? '允许安全重试' : '不可重试'}</div>}
    {v.reason && <div>{reasons[v.reason] ?? phases[v.reason] ?? v.reason}</div>}
    {v.state === 'succeeded' && v.confirmation && <div>{reasons[v.confirmation]}</div>}
    {v.lateOutcome && <div>迟到回执 · {states[v.lateOutcome]}</div>}
    {v.finding && <div>{reasons[v.finding]}</div>}
    {v.retryable && <div>可重新预检</div>}
    <small className={s.code}>节点 {v.nodeId}</small>
    {v.retryOf && <small className={s.code}>原操作 {v.retryOf}</small>}
    {v.retriedBy && <small className={s.code}>后续群控 {v.retriedBy}</small>}
    {!preview && <details><summary>操作号与回执</summary>
      <Details values={[[ '操作号', v.operationId ], ['批次', v.wave ? String(v.wave) : '未分配'],
        ['发送次数', String(v.attempts)], ['截止', time(v.deadline)], ['发送', time(v.sentAt)],
        ['送达', time(v.receivedAt)], ['结算', time(v.finishedAt)]]} />
    </details>}
  </article>
}

export default function Results({ item, nodes }: { item: Batch; nodes?: ActionNode[] }) {
  const { summary: v, intent: i } = item
  const preview = v.state === 'preview'
  const routes = new Map(i.routes?.map(r => [r.nodeId, r.endpointId]))
  // Never apply a single device's unit to an incompatible group or an old capability.
  const available = new Map(nodes?.map(n => [n.node.id, n]))
  const schemas = item.items.filter(row => row.wave).map(row => {
    const node = available.get(row.nodeId)
    return node?.node.version === row.capability ? node.actions.find(a => a.key === v.action)?.inputs : undefined
  })
  const fields = schemas[0]?.filter(f => schemas.every(spec => spec?.some(v => v.key === f.key && v.unit === f.unit)))
  return <div className={s.stack}>
    <div className={css.head}><strong>{v.groupName} · {actionName(v.action)}</strong><span>组修订 {v.groupRevision}</span>
      <span>{phase(v)}</span></div>
    <Totals counts={v.counts} />
    <div className={s.note}>
      <div>{!preview && '当前第 ' + v.currentWave + ' 批 · '}共 {v.waves} 批 · 每批最多 {i.batchSize} 台 · 单台超时 {i.timeoutSeconds} 秒</div>
      <div>累计 {i.failureLimit} 台失败、待核对或发送前被拦截即暂停{i.pauseBetween && ' · 每批结束后暂停'}</div>
      <div>{describeInputs(i.inputsJson, fields)}</div>
      <div className={s.code}>原始输入 {i.inputsJson}</div>
      <div className={s.code}>快照 {v.snapshotId}</div>
      {v.retryOf && <div className={s.code}>原群控 {v.retryOf}</div>}
      {preview ? <div>预检有效至 {time(item.expiresAt)}</div> : <div><div className={s.code}>群控号 {v.id}</div>
        <div><PageLink to="audit" params={{ cause: v.id }} label="查看相关审计" /></div>
      </div>}
    </div>
    {v.counts.unknown > 0 && <div>结果不明的目标仅对账。请到设备动作页按操作号核对现场结果。</div>}
    <div className={css.targets}>{item.items.map(row =>
      <Target key={row.nodeId} item={row} preview={preview} route={routes.get(row.nodeId)} />)}</div>
  </div>
}
