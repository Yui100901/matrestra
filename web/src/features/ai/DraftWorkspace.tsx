import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import { reason } from '../../api/client'
import type { AssistantDecision, AssistantProposalDetail, AssistantTurn } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { LoadState, Panel } from '../../ui'
import type { Section } from './Assistant'
import Conversation from './Conversation'
import Proposal, { ProposalName } from './Proposal'
import Tools from './Tools'
import s from '../../patterns/Fields.module.css'

const tool = 'graph.save_draft'

type Props = Context & { focus?: string; section?: Section; open?: (section: Section) => void; offline?: boolean; onDraft?: (unsent: boolean) => void }

export default function DraftWorkspace(props: Props) {
  const { client, account, focus, section, open } = props
  const points = [...account.permissions, ...account.scoped]
  const manager = section === 'tools' && points.includes('ai.tools')
  const proposer = points.includes('ai.propose') && points.includes('engine.edit')
  const view = points.includes('engine.read') && (points.includes('ai.propose') || points.includes('ai.approve'))
  const tools = useRead(client, 'assistantTools', !focus && (manager || proposer))
  const list = useRead(client, 'assistantProposals', view && !focus && (section === 'reviews' || proposer))
  const exact = useQuery(client, 'assistantProposal', { id: focus ?? '' }, view && !!focus)
  const [detail, show] = useState<AssistantProposalDetail>()
  const [id, edit] = useState('')
  const [notice, report] = useState('')
  const { run, busy, error } = useAction()

  async function lookup(operation: string) {
    edit(operation)
    show(undefined)
    show(await client.call('assistantProposal', { id: operation }))
  }
  async function refresh() {
    await Promise.all([tools.reload(), list.reload()])
    if (detail) await lookup(detail.proposal.id)
  }
  async function submit(turn: AssistantTurn) {
    report('')
    const item = await client.call('assistantNominate', { tool, turnId: turn.id })
    open?.('reviews')
    await list.reload()
    await lookup(item.id)
  }
  async function apply(decision: AssistantDecision, token: string) {
    report('')
    try {
      await client.call('assistantDecisionApply', { decision, token })
    } catch (err) {
      // Never resend a command after losing its response.
      report(reason(err) + '。已按操作编号重新查询，请以原回执为准。')
    }
    if (focus) {
      exact.reload()
      return
    }
    await list.reload()
    try {
      await lookup(decision.id)
    } catch {
      report('暂时无法核对结果，请恢复连接后查询原回执。请勿重复提交。')
    }
  }
  function proposal(turn: AssistantTurn, working: boolean) {
    const plan = turn.suggestion?.plan
    if (!turn.suggestion?.valid) return null
    if (!plan?.graphId) return <div className={s.muted}>当前为独立预览。若要替换草稿，请选择已有执行图并按最新修订重新生成、核对。</div>
    if (!proposer) return <div className={s.muted}>当前仅可核对建议。发起保存需具备提案和目标图编辑权限。</div>
    const existing = list.data?.items.find(p => p.turnId === turn.id)
    if (existing) return <div className={s.actions}>
      <span className={s.code}>操作编号 {existing.id}</span>
      <Button disabled={busy || working} onClick={() => { open?.('reviews'); void run(() => lookup(existing.id)) }}>核对提案与回执</Button>
    </div>
    const enabled = tools.data?.policies.some(p => p.enabled && p.tool === tool && p.graphId === plan.graphId &&
      p.memberId === account.member.id && p.memberRevision === account.member.revision)
    if (!enabled || !turn.suggestion.grants.some(g => g.permission === 'engine.edit' && g.state === 'granted')) {
      return <div className={s.muted}>暂不能保存，请核对该图的编辑权限和草稿工具授权。</div>
    }
    return <div className={s.note}>
      <div className={s.code}>{plan.graphId} · 图修订 {plan.graphRevision}</div>
      <p>提交后，有权审批此图的成员可查看本轮问题与完整候选图。提案有效 15 分钟，继续在本会话提问会使原提案失效。</p>
      <p>现在仅申请审批。获独立批准后，需在原登录会话确认才能替换未发布的草稿。</p>
      <Button disabled={working || busy} onClick={() => void run(() => submit(turn))}>提交保存提案</Button>
      {error && <Alert type="error" title={error} />}
    </div>
  }

  if (focus) return <Panel title="提案与回执">
    {notice && <Alert showIcon type="warning" title={notice} />}
    {!view ? <LoadState state="forbidden" /> :
      exact.error ? <Alert type="error" title={exact.error} action={<Button onClick={exact.reload}>重试读取</Button>} /> :
        exact.data ? <Proposal client={client} detail={exact.data} busy={busy} recover={apply} /> : <LoadState state="loading" />}
  </Panel>

  return <>
    <div hidden={section !== 'chat'}>
      <Conversation {...props} active={section === 'chat'} settings={() => open?.('models')} proposal={proposal}
        submitted={list.data?.items.map(p => p.turnId) ?? []} />
    </div>
    {(manager || section === 'chat') && tools.error && <Alert type="warning" showIcon title={tools.error} />}
    {view && section === 'reviews' && <Panel title="提案与回执" extra={<Button disabled={busy}
      onClick={() => void run(async () => { report(''); await refresh() })}>刷新提案</Button>}>
      <div className={s.stack}>
        <div className={s.row}>
          <label className={s.grow}>
            <Input aria-label="操作编号" placeholder="输入操作编号查询原回执" value={id} maxLength={80} disabled={busy}
              onChange={e => { edit(e.target.value.trim()); show(undefined); report('') }} />
          </label>
          <Button disabled={busy || !id} onClick={() => void run(async () => { report(''); await lookup(id) })}>查询原回执</Button>
        </div>
        {notice && <Alert showIcon type="warning" title={notice} />}
        {(list.error || error) && <Alert showIcon type="error" title={list.error || error} />}
        {detail && <Proposal client={client} detail={detail} busy={busy} recover={apply} />}
        <div className={s.muted}>最近 50 条可见提案。关闭工具后仍可按操作编号追溯回执。</div>
        {list.data?.items.length === 0 && <div>暂无可见提案</div>}
        {list.data?.items.map(p => <div className={s.row} key={p.id}>
          <div className={s.grow}><ProposalName item={p} /></div>
          <Button disabled={busy} onClick={() => void run(async () => { report(''); await lookup(p.id) })}>查看提案</Button>
        </div>)}
      </div>
    </Panel>}
    {manager && tools.data && <Tools {...props} tools={tools.data} refreshTools={refresh} />}
  </>
}
