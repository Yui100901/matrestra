import { useRef, useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import type { AssistantDecision, ControlDecisionImpact, ControlGrant, ControlRecord } from '../../api/generated'
import { reason } from '../../api/client'
import { Panel } from '../../ui'
import { Details } from '../../patterns/Review'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import { requestKey } from '../engine/model'
import ControlPolicies, { keyOf, operation } from './ControlPolicies'
import s from '../../patterns/Fields.module.css'

const states: Record<string, string> = {
  pending: '等待独立复核', approved: '复核通过，等待本人执行', revoked: '已撤销', expired: '提案已过期',
  rejected: '已驳回', admitted: '业务已受理',
}
const results: Record<string, string> = {
  not_sent: '尚未执行', success: '执行成功', running: '执行中', review: '结果不明，须在原作业核对', paused: '已暂停',
  blocked: '已阻断', partial: '部分完成', failed: '执行失败', timeout: '执行超时',
}
const actions: Record<string, string> = {
  approve: '通过独立复核', reject: '驳回受限提案', execute: '执行已复核操作', withdraw: '撤回受限提案',
}
const notes: Record<string, string> = {
  approve: '仅批准当前目标和参数。发起人须在原会话中执行，审批不会触发操作。',
  reject: '驳回后此提案失效。', execute: '使用本人业务授权执行一次。连接中断后请按提案编号核对原回执。',
  withdraw: '撤回后已有批准失效，无法继续执行。',
}
const date = (v: number) => new Date(v).toLocaleString('zh-CN', { hour12: false })
type Plan = { impact: ControlDecisionImpact; decision: AssistantDecision }

function Impact({ item: { policy: p, impact: v } }: { item: ControlGrant | ControlRecord }) {
  return <Details values={[
    ['操作', operation(p.target)], ['工具', p.target.tool + ' · ' + p.target.option],
    ['发起人', p.memberId + ' · 修订 ' + p.memberRevision], ['目标', v.name + ' · ' + p.target.id],
    ['当前状态', '目标修订 ' + p.target.revision + ' · 策略修订 ' + p.revision],
    ['执行影响', v.published ? '新增一次版本 ' + v.published + ' 的计算记录，共 ' + v.steps + ' 步。使用原默认值，不改变草稿或触发下游。' :
      '以发起人的 SSH 身份派发一次单机只读作业，保留原业务记录。主机配置和凭据保持不变。'],
    ...(v.binding ? [['连接版本', 'SSH 绑定 ' + v.binding + ' · 凭据 ' + v.credentialVersion] as [string, string]] : []),
  ]} />
}

export default function Controls(props: Context & { focus?: string; policies?: boolean }) {
  const { client, account } = props
  const manager = !!props.policies && !props.focus && account.permissions.includes('ai.configure')
  const request = !props.policies && !props.focus && account.permissions.includes('ai.request')
  const history = request || !props.policies && account.permissions.includes('ai.review')
  const config = useRead(client, 'assistantControls', manager || request)
  const [before, jump] = useState(0)
  const list = useQuery(client, 'controlHistory', { before, id: props.focus }, history)
  const requests = useRef(new Map<string, string>())
  const [plan, review] = useState<Plan>()
  const [notice, report] = useState('')
  const { run, busy, error, clear } = useAction()
  const available = config.data?.grants.filter(g => g.active && g.policy.memberId === account.member.id)
  async function refresh() {
    clear()
    list.reload()
    await config.reload()
  }
  function decide(r: ControlRecord, action: string) {
    const decision = { action, id: r.id, revision: r.revision }
    void run(async () => {
      const impact = await client.call('controlDecisionPreview', decision)
      review({ decision, impact })
    })
  }
  function submit({ policy }: ControlGrant) {
    void run(async () => {
      // A manual retry after losing the response must find the same proposal.
      const id = keyOf(policy) + '.' + policy.revision
      const key = requests.current.get(id) ?? requestKey()
      requests.current.set(id, key)
      report('')
      try {
        const saved = await client.call('controlRequest', { policy, key })
        requests.current.delete(id)
        report(saved.state === 'pending' ? '已提交受限提案，等待其他人员独立复核' : '已核对原提案 · ' + states[saved.state])
      } finally {
        jump(0)
        list.reload()
      }
    })
  }
  return <>
    {config.error && <Alert type="error" title={config.error} />}
    {manager && config.data && <ControlPolicies {...props} config={config.data} refresh={refresh} />}
    {history && <Panel title="受限提案与回执" extra={<Button disabled={busy} onClick={() => void refresh()}>刷新受限提案</Button>}>
      <div className={s.stack}>
        {notice && <Alert type="info" showIcon title={notice} />}
        {(list.error || error) && <Alert type="error" title={list.error || error} />}
        {request && <div className={s.note}>
          <strong>可发起的操作</strong>
          {!available?.length && <p>暂无已授权的受限动作。请联系策略配置人，检查成员、目标与业务权限。</p>}
          {!!available?.length && <p>现在只提交提案，十分钟内有效。复核通过后，需本人在原会话中另行执行。</p>}
          {available?.map(g => <div className={s.row} key={keyOf(g.policy)}>
            <div className={s.grow}>{operation(g.policy.target)}<div>{g.impact.name} · 修订 {g.policy.target.revision}</div>
              <details><summary>预览受限操作</summary><Impact item={g} /></details>
            </div>
            <Button disabled={busy} onClick={() => submit(g)}>提交独立复核</Button>
          </div>)}
        </div>}
        {list.data && !list.data.items.length && <div className={s.muted}>本页暂无可见的提案</div>}
        {list.data?.items.map(r => <div key={r.id} className={s.row}>
          <div className={s.grow}>
            <div><Tag color={r.state === 'pending' ? 'orange' : r.state === 'approved' ? 'blue' : undefined}>{states[r.state]}</Tag>
              <strong>{operation(r.policy.target)}</strong></div>
            <div>{r.impact.name} · {date(r.createdAt)} · {results[r.result] ?? '请核对原作业'}</div>
            <div className={s.code}>提案 {r.id}</div>
            {r.runId && <div className={s.code}>业务回执 {r.runId}</div>}
            <details><summary>查看影响与复核记录</summary>
              <Impact item={r} />
              <div className={s.code}>复核人 {r.reviewer || '暂无'}</div>
              <div>提案截止 {date(r.expiresAt)} · 最后更新 {date(r.updatedAt)}</div>
            </details>
          </div>
          <div className={s.actions}>
            {r.canReview && (r.canApprove ? ['approve', 'reject'] : ['reject']).map(k => <Button key={k} onClick={() => decide(r, k)}>{actions[k]}</Button>)}
            {r.own && r.state === 'approved' && <Button type="primary" onClick={() => decide(r, 'execute')}>{actions.execute}</Button>}
            {r.own && ['pending', 'approved'].includes(r.state) && <Button onClick={() => decide(r, 'withdraw')}>{actions.withdraw}</Button>}
            {r.runId && <>
              <Button disabled={busy} onClick={() => void run(async () => {
                const current = await client.call('controlReceipt', { id: r.id })
                report('已核对原回执 · ' + (results[current.result] ?? current.result))
                list.reload()
              })}>核对原回执</Button>
              {r.impact.published ? <PageLink to="engine" label="查看原运行" params={{ graph: r.policy.target.id, run: r.runId }} /> :
                r.own && <PageLink to="ops" label="查看原作业" params={{ run: r.runId }} />}
            </>}
          </div>
        </div>)}
        <div className={s.actions}>
          {!!before && <Button onClick={() => jump(0)}>返回最新提案</Button>}
          {!!list.data?.next && <Button onClick={() => jump(list.data!.next)}>更早提案</Button>}
        </div>
      </div>
    </Panel>}
    {plan && <Sensitive client={client} title={actions[plan.decision.action]!} danger={notes[plan.decision.action]!}
      close={() => review(undefined)}
      unchanged={async () => JSON.stringify(await client.call('controlDecisionPreview', plan.decision)) === JSON.stringify(plan.impact)}
      {...(plan.impact.requiresProof ? { verify: proof => client.call('controlDecisionReview', { decision: plan.decision, proof }) } :
        { acknowledge: () => client.call('controlDecisionReview', { decision: plan.decision }) })}
      submit={async token => {
        try {
          await client.call('controlDecisionApply', { decision: plan.decision, token })
          report('')
        } catch (err) {
          report(reason(err) + '。已刷新提案，请核对原回执。')
        }
        list.reload()
      }}>
      <Impact item={plan.impact.record} />
      <div className={s.code}>提案 {plan.decision.id} · 修订 {plan.decision.revision}</div>
      {plan.impact.record.reviewer && <div className={s.code}>复核人 {plan.impact.record.reviewer}</div>}
      <div>截止 {date(plan.impact.record.expiresAt)}</div>
    </Sensitive>}
  </>
}
