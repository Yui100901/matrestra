import { useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import type { AssistantDecision, AssistantProposal, AssistantProposalDetail } from '../../api/generated'
import type { Client } from '../../api/client'
import Sensitive from '../../patterns/Sensitive'
import { DraftReport } from './Drafts'
import s from '../../patterns/Fields.module.css'

const states: Record<string, string> = {
  pending: '等待独立审批', approved: '已批准，等待发起人保存', rejected: '已驳回',
  revoked: '已撤销', expired: '已过期', saved: '已保存草稿', unknown: '结果待核对',
}
const labels: Record<string, string> = {
  approve: '批准提案', reject: '驳回提案', withdraw: '撤回提案', execute: '保存未发布草稿',
}
const warnings: Record<string, string> = {
  approve: '请核对完整候选图和目标修订。批准后仅发起人可在原会话中保存一次。此操作不授权生产写入。',
  reject: '驳回后无法再次提交同一份建议。',
  withdraw: '撤回后已授予的批准失效，此提案不能再保存。',
  execute: '将整张候选图替换到目标修订上，原草稿未发布的改动将被覆盖。不会发布、启动运行或改变触发器。',
}
const date = (ms: number) => new Date(ms).toLocaleString('zh-CN', { hour12: false })

export function ProposalName({ item }: { item: AssistantProposal }) {
  return <>
    <Tag color={item.state === 'saved' ? 'green' : item.state === 'unknown' ? 'orange' : undefined}>{states[item.state] ?? '需核对'}</Tag>
    <strong>{item.target.name}</strong> · 图修订 {item.target.revision}
    <div className={s.code}>操作编号 {item.id}</div>
  </>
}

function Summary({ item }: { item: AssistantProposal }) {
  return <div className={s.note}>
    <ProposalName item={item} />
    <div>目标图 <span className={s.code}>{item.target.id}</span> · {item.target.latest ? '已发布版本 ' + item.target.latest : '尚未发布'}</div>
    <div>意图 · {item.question}</div>
    <div>发起成员 <span className={s.code}>{item.memberId}</span></div>
    {item.approvedBy && <div>审批成员 <span className={s.code}>{item.approvedBy}</span></div>}
    <div>{item.tool.label} · {item.tool.risk === 'low' ? '低风险 · ' : ''}仅手动入口 · 策略修订 {item.policyRevision} · 提案修订 {item.revision}</div>
    <div className={s.code}>{item.tool.id} · v{item.tool.version} · {item.tool.permission}</div>
    <div>{date(item.createdAt)} 发起 · {date(item.expiresAt)} 到期</div>
  </div>
}

export default function Proposal({ client, detail, busy, recover }: {
  client: Client; detail: AssistantProposalDetail; busy: boolean
  recover: (decision: AssistantDecision, token: string) => Promise<void>
}) {
  const [decision, confirm] = useState<AssistantDecision>()
  const { proposal: item, report } = detail
  const receipt = item.receipt
  const live = item.state === 'pending' || item.state === 'approved'
  return <div className={s.stack}>
    <Summary item={item} />
    {receipt.state === 'committed' ?
      <Alert showIcon type="success" title={'已保存未发布草稿 · 修订 ' + receipt.revision}
        description={date(receipt.at) + ' · 回执 ' + receipt.operationId + ' · 未发布，未启动运行。'} />
      : receipt.state === 'not_sent' ?
        <Alert showIcon type="info" title="保存命令未发出"
          description={live && '保存将完整替换原草稿，不合并已有改动。不会发布、启动运行、改权限或启用触发器。'} />
        : <Alert showIcon type="warning" title="结果不明，已阻止重复提交" description="请按操作编号核对原始回执和执行图修订，切勿另发相同操作。" />}
    {receipt.state === 'committed' && <div className={s.stack}>
      <div className={s.muted}>有编辑权的成员可在下一次保存或发布之前，取回此次替换前的草稿。</div>
      <div><Button href={'/console/engine?graph=' + encodeURIComponent(item.target.id)}>打开目标执行图</Button></div>
    </div>}
    <DraftReport data={report} reviewing />
    {live && <div className={s.actions}>
      {item.actions.map(action => labels[action] && <Button key={action} disabled={busy}
        type={action === 'execute' || action === 'approve' ? 'primary' : 'default'}
        onClick={() => confirm({ id: item.id, action, revision: item.revision })}>{labels[action]}</Button>)}
      {!item.actions.some(a => a === 'approve' || a === 'execute') &&
        <div className={s.muted}>请由发起人和本策略配置人以外的有权成员审批，再由发起人在原登录会话保存。若权限、提案或目标已变化，请刷新核对。</div>}
    </div>}
    {decision && <Sensitive client={client} title={labels[decision.action]!} danger={warnings[decision.action]!}
      acknowledge={() => client.call('assistantDecisionReview', { decision })}
      unchanged={async () => JSON.stringify(await client.call('assistantProposal', { id: decision.id })) === JSON.stringify(detail)}
      submit={token => recover(decision, token)} close={() => confirm(undefined)}>
      <Summary item={item} />
      <div>{report.draft.nodes.length} 个步骤 · {report.draft.edges.length} 条连线</div>
      <div className={s.code}>编译摘要 {report.digest}</div>
      <details><summary>核对完整参数</summary><pre className={s.wrap}>{JSON.stringify(report.draft, null, 2)}</pre></details>
    </Sensitive>}
  </div>
}
