import { PageLink } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import type { Batch, BatchCounts, BatchItem, BatchSummary } from '../../api/generated'
import { actionName, describeInputs, pendingChecks } from '../../patterns/deviceFields'
import { Details } from '../../patterns/Review'
import { Status } from '../../ui'
import { stamp, time } from '../telemetry/common'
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
  const reason = v.reason === 'unknown' && !pendingChecks(v) ? '已人工核对' : phases[v.reason]
  return [phases[v.state], reason].filter(Boolean).join(' · ')
}

export function Totals({ counts: v }: { counts: BatchCounts }) {
  const values = { '总计': v.total, '待发': v.waiting, '在途': v.inFlight, '成功': v.succeeded,
    '失败': v.failed, '跳过': v.skipped, '结果未知': v.unknown }
  return <div className={css.totals} aria-label="按冻结目标统计">{Object.entries(values).map(([key, count]) =>
    <div key={key} aria-label={key + ' ' + count}><span>{key}</span><strong>{count}</strong></div>)}</div>
}

function Target({ item: v, batch, route }: { item: BatchItem; batch?: string; route?: string }) {
  const preview = !batch
  const label = preview ? (v.wave ? '第 ' + v.wave + ' 批' : '预检排除') : v.finding ? '原结果未知' : states[v.state]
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
    {batch && v.state === 'unknown' && <div>
      <PageLink to="actions" params={{ node: v.nodeId, operation: v.operationId, batch }}
        label={v.finding ? '查看核对记录' : '核对原操作'} />
    </div>}
    {v.retryable && <div>可重新预检</div>}
    <small>节点 {preview ? <code>{v.nodeId}</code> : <CopyableID value={v.nodeId} label="复制节点标识" />}</small>
    {v.retryOf && <small>原操作 <CopyableID value={v.retryOf} label="复制原操作号" /></small>}
    {v.retriedBy && <small>后续群控 <CopyableID value={v.retriedBy} label="复制后续群控号" />
      <PageLink to="batches" params={{ batch: v.retriedBy }} label="查看重试记录" /></small>}
    {!preview && <details><summary>操作号与回执</summary>
      <Details values={[[ '操作号', v.operationId ], ['批次', v.wave ? String(v.wave) : '未分配'],
        ['发送次数', String(v.attempts)], ['截止', stamp(v.deadline)], ['发送', stamp(v.sentAt)],
        ['送达', stamp(v.receivedAt)], ['结算', stamp(v.finishedAt)],
        ['可信属性确认', stamp(v.confirmedAt)], ['确认样本', v.readingId || '—'], ['迟到回执时间', stamp(v.lateAt)]]} />
    </details>}
  </article>
}

export default function Results({ item }: { item: Batch }) {
  const { summary: v, intent: i } = item
  const preview = v.state === 'preview'
  const routes = new Map(i.routes?.map(r => [r.nodeId, r.endpointId]))
  return <div className={s.stack}>
    <div className={css.head}><strong>{v.groupName} · {actionName(v.action)}</strong><span>组修订 {v.groupRevision}</span>
      <span>{phase(v)}</span></div>
    <Totals counts={v.counts} />
    <div className={s.note}>
      <div>{!preview && '当前第 ' + v.currentWave + ' 批 · '}共 {v.waves} 批 · 每批最多 {i.batchSize} 台 · 单台超时 {i.timeoutSeconds} 秒</div>
      <div>累计 {i.failureLimit} 台失败、结果未知或发送前被拦截即暂停{i.pauseBetween && ' · 每批结束后暂停'}</div>
      <div>{describeInputs(i.inputsJson, v.parameters)}</div>
      {v.parameters?.some(p => p.mixed) && <div>目标间规格不同，未合并标注单位。请按各设备的能力版本核对。</div>}
      <div className={s.code}>原始输入 {i.inputsJson}</div>
      <div>{v.frozenAt ? '冻结于 ' + time(v.frozenAt) : '旧记录未保存冻结时间'} · {v.approvedAt ?
        '已审批 ' + time(v.approvedAt) : v.frozenAt ? '无需额外快照审批' : '旧记录未保存审批状态'}</div>
      <div>快照 {preview ? <code>{v.snapshotId}</code> : <CopyableID value={v.snapshotId} label="复制快照编号" />}</div>
      {v.retryOf && <div>原群控 <CopyableID value={v.retryOf} label="复制原群控号" />
        <PageLink to="batches" params={{ batch: v.retryOf }} label="查看原批次" /></div>}
      {preview ? <div>预检有效至 {time(item.expiresAt)}</div> : <div><div>群控号 <CopyableID value={v.id} label="复制群控号" /></div>
        <div><PageLink to="audit" params={{ cause: v.id }} label="查看相关审计" /></div>
      </div>}
    </div>
    {v.counts.unknown > 0 && <div>已核对 {v.reconciled ?? 0} 台 · 待核对 {pendingChecks(v)} 台
      {pendingChecks(v) > 0 && '。请点「核对原操作」逐台核实现场结果。'}</div>}
    <div className={css.targets}>{item.items.map(row =>
      <Target key={row.nodeId} item={row} batch={preview ? undefined : v.id} route={routes.get(row.nodeId)} />)}</div>
  </div>
}
