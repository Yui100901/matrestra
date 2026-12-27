import { useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import type { ProductionRelease, Proof, ReleaseCommand, ReleaseDetail } from '../../api/generated'
import { Client } from '../../api/client'
import { Panel } from '../../ui'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { PlanFacts, Progress } from './Plans'
import s from '../../patterns/Fields.module.css'

const stamp = (v: number) => new Date(v).toLocaleString()
const labels: Record<string, string> = {
  preview: '待提交', pending: '待独立审批', approved: '待本人执行', rejected: '已驳回', withdrawn: '已撤回',
  expired: '已过期', running: '执行中', success: '检查通过', paused: '已暂停',
  request: '提交申请', approve: '批准', reject: '驳回', execute: '执行已批准变更', withdraw: '撤回申请', target: '目标回执',
  receive: '登记原件', verify: '复核原件', send: '传送前', deployed: '目标内容', reconciled: '核对回执',
}
const warnings: Record<string, string> = {
  approve: '批准将授权原申请人按以下顺序切换生产服务一次。请核对原件、目标、健康检查和恢复安排。',
  reject: '驳回后本次申请结束，不能继续执行。',
  execute: '将逐台切换生产版本，可能中断服务。检查失败时已生效的变更会保留，后续目标暂停。文件回滚不会恢复数据。',
  withdraw: '撤回后本次申请终止，已签发的批准不能继续使用。',
}
export function ReleaseSummary({ item: v }: { item: ProductionRelease }) {
  const color = v.state === 'success' ? 'success' : v.state === 'paused' ? 'error' : v.state === 'pending' ? 'warning' : 'default'
  return <div className={s.grow}>
    <Tag color={color}>{labels[v.state] ?? v.state}</Tag>
    <strong>{v.restoreId ? '原件回滚' : '生产发布'}</strong> · {stamp(v.createdAt)}
    <div>{v.reason}</div><div className={s.code}>申请 {v.id} · 修订 {v.revision}</div>
    <div className={s.code}>原件 {v.artifactId}</div>
  </div>
}

function Facts({ v }: { v: ReleaseDetail }) {
  return <div className={s.stack}>
    <div className={s.note}>
      <ReleaseSummary item={v} />
      <div className={s.code}>申请人 {v.applicant} · 有效期至 {stamp(v.expiresAt)}</div>
      {v.restoreId && <div className={s.code}>恢复自 {v.restoreId}</div>}
      <div>风险与处置　{v.risk}</div>
      {v.approver && <div>审批人 {v.approver} · {labels[v.decision]} · {v.comment}</div>}
      {v.executor && <div className={s.code}>执行人 {v.executor} · 作业 {v.jobId}</div>}
    </div>
    {v.dataChange && <Alert type="warning" title="涉及不可逆变更" description="文件回滚不会撤销数据库变更。请按专项方案单独核对和恢复。" />}
    {v.state === 'paused' && <Alert type="error" title="后续批次已暂停" description="请核查已生效版本。回执不明时先在跨机部署页核对，恢复原件需从历史记录另行申请。" />}
    {v.targets.map((d, i) => <div className={s.stack} key={d.id}>
      <strong>第 {i + 1} 批 · {d.target.name}</strong>
      <PlanFacts plan={d} />
      {d.jobId && <Progress item={d} />}
    </div>)}
  </div>
}

type Props = {
  client: Client, item: ReleaseDetail, canRollback: boolean, restore: () => void
  refresh: (v: ProductionRelease) => void, close: () => void
}
export default function ReleaseRecord({ client, item: v, canRollback, restore, refresh, close }: Props) {
  const [comment, edit] = useState('')
  const [change, confirm] = useState<ReleaseCommand>()
  const { run, error, busy } = useAction()
  useDraft(!!comment)
  const deciding = v.actions.some(a => a === 'approve' || a === 'reject')
  const ref = { id: v.id, revision: v.revision, projectId: v.projectId }
  const verified = ['success', 'paused'].includes(v.state) && v.targets.some(d => d.status === 'success' && d.healthy)
  const submit = async (command: ReleaseCommand, token?: string) => {
    const updated = await client.call('releaseApply', { change: command, token })
    edit('')
    refresh(updated)
  }
  const identity = (action: string) => action === 'approve' || action === 'execute'
  const prepare = (action: string) => run(async () => {
    const command = { ...ref, action, comment: deciding ? comment.trim() : '' }
    if (action === 'request') return submit(command)
    if (identity(action)) await client.call('releaseCheck', command)
    confirm(command)
  })
  return <Panel title="变更与审批记录" extra={<Button onClick={close}>返回发布列表</Button>}>
    <div className={s.stack}>
      <Facts v={v} />
      <details open={deciding}>
        <summary>原件核验记录 · 最近 {v.checks.length} 条</summary>
        {v.checks.map(c => <div className={s.row} key={c.id}>
          <Tag color={c.valid ? 'success' : 'error'}>{c.valid ? '通过' : '异常'}</Tag>
          {labels[c.action] ?? c.action} · {stamp(c.at)} · {c.actor}
        </div>)}
      </details>
      {!!v.events.length && <div>
        <strong>时间线与审计索引</strong>
        {v.events.map(e => <div key={e.id} className={s.row}>
          <div className={s.grow}>
            {stamp(e.at)} · {labels[e.action] ?? e.action} · {e.actor}
            {e.detail && <div>{e.detail}</div>}
            <div className={s.code}>{v.id}.{e.id}</div>
          </div>
        </div>)}
      </div>}
      {deciding && <label className={s.field}>审批意见<Input.TextArea aria-label="审批意见" maxLength={500} rows={3} value={comment}
        placeholder="请说明批准或驳回的依据" onChange={e => edit(e.target.value)} /></label>}
      {error && <Alert type="error" title={error} />}
      {v.state === 'preview' && <span className={s.muted}>提交后需其他人员独立审批，不会开始部署。申请人可在执行前撤回。</span>}
      {v.state === 'pending' && !deciding && <span>等待另一名有权限的人员审批。</span>}
      {v.state === 'approved' && !v.actions.includes('execute') && <span>只有原申请人通过实时资格复核后才能执行。</span>}
      <div className={s.actions}>
        {v.actions.map(action => <Button key={action} aria-label={labels[action]} type={action === 'withdraw' || action === 'reject' ? 'default' : 'primary'}
          disabled={busy || deciding && !comment.trim()} danger={action === 'execute' || action === 'reject'}
          onClick={() => void prepare(action)}>{labels[action]}</Button>)}
        {canRollback && verified && <Button onClick={restore}>用此原件申请回滚</Button>}
        <Button onClick={() => refresh(v)}>刷新状态</Button>
      </div>
      {change && <Sensitive client={client} title={labels[change.action] ?? '复核变更'} danger={warnings[change.action] ?? '请核对操作与范围。'}
        {...(identity(change.action)
          ? { verify: (proof: Proof) => client.call('releaseReview', { proof, change }) }
          : { acknowledge: () => client.call('releaseReview', { change }) })}
        submit={token => submit(change, token)} close={() => confirm(undefined)}>
        <Facts v={v} />
        {change.comment && <div className={s.note}>审批意见　{change.comment}</div>}
      </Sensitive>}
    </div>
  </Panel>
}
