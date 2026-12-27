import { useState } from 'react'
import { Alert, Button, Select, Tag } from 'antd'
import type { AssistantPolicy, AssistantTools } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageLink } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import { Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

type Change = { policy: AssistantPolicy; targetRevision: number; graph: string; member: string }

export default function Tools({ client, account, tools, refreshTools }: Context & {
  tools: AssistantTools
  refreshTools: () => Promise<void>
}) {
  const [graph, chooseGraph] = useState<string>()
  const [member, chooseMember] = useState<string>()
  const [change, confirm] = useState<Change>()
  const [notice, report] = useState('')
  const tool = tools.installed.find(t => t.id === 'graph.save_draft')
  const read = [...account.permissions, ...account.scoped].includes('engine.read')
  const graphs = useRead(client, 'graphList', !!tool && read)
  const target = graphs.data?.find(g => g.id === graph)
  const actor = tools.members.find(m => m.id === member)
  const current = tools.policies.find(p => p.graphId === graph && p.memberId === member)
  const active = current?.enabled && current.memberRevision === actor?.revision
  async function reload() {
    await Promise.all([graphs.reload(), refreshTools()])
  }
  function review() {
    if (!actor || !target || !tool || active) return
    confirm({
      graph: target.name, member: actor.displayName, targetRevision: target.revision,
      policy: { tool: tool.id, memberId: actor.id, memberRevision: actor.revision,
        graphId: target.id, enabled: true, revision: current?.revision ?? 0 },
    })
  }
  return <Panel title="草稿工具授权" extra={<Button onClick={() => { report(''); void reload() }}>刷新工具策略</Button>}>
    <div className={s.stack}>
      {notice && <Alert showIcon type="success" title={notice} />}
      {!tool ? <div>未安装或未启用执行图工具。<PageLink to="modules" label="核对执行图模块" /></div> : <>
        <div className={s.actions}><Tag color="blue">{tool.risk === 'low' ? '低风险 · 需审批' : '需审批'}</Tag><strong>{tool.label}</strong>
          <span className={s.code}>{tool.id} · v{tool.version}</span></div>
        <div className={s.muted}>默认关闭。每条策略只允许一名成员向一张图提交提案。保存仍需本人拥有编辑权、独立审批和原会话确认。仅支持未停用的单一手动入口。</div>
        {!tools.members.length && <div>没有可选发起人。请先分配「发起并提交已批准的草稿」（ai.propose）。</div>}
        {!read ? <div>选择授权执行图需要读取权（engine.read）。</div> :
          graphs.data?.length === 0 && <div>没有可见的执行图。请先创建或申请读取已有执行图。</div>}
        {graphs.error && <Alert showIcon type="warning" title={graphs.error} />}
        <div className={s.fields}>
          <label className={s.field}>发起成员
            <Select aria-label="发起成员" placeholder="选择具有提案权限的成员" value={actor?.id} onChange={chooseMember}
              options={tools.members.map(m => ({ value: m.id, label: m.displayName + ' · ' + m.id.slice(-6) }))} />
          </label>
          <label className={s.field}>授权执行图
            <Select aria-label="授权执行图" disabled={!read} placeholder="选择已有执行图" value={target?.id} onChange={chooseGraph}
              options={graphs.data?.map(g => ({ value: g.id, label: g.name + ' · 修订 ' + g.revision }))} />
          </label>
        </div>
        <div className={s.actions}>
          <Button disabled={!actor || !target || active} onClick={review}>{active ? '已启用' : '启用草稿工具'}</Button>
          <PageLink to="grants" label="核对草稿授权" />
          <PageLink to="engine" label="查看执行图" />
        </div>
        {tools.policies.map(p => {
          const who = tools.members.find(m => m.id === p.memberId)
          const name = graphs.data?.find(g => g.id === p.graphId)?.name
          const enabled = p.enabled && who?.revision === p.memberRevision
          return <div className={s.row} key={p.memberId + '.' + p.graphId}>
            <div className={s.grow}>
              <Tag color={enabled ? 'green' : undefined}>{enabled ? '已启用' : p.enabled ? '人员需复核' : '已关闭'}</Tag>
              {who?.displayName ?? p.memberId} · {name ?? p.graphId} · 策略修订 {p.revision}
              <div className={s.code}>{p.memberId} / {p.graphId}</div>
            </div>
            {p.enabled && <Button danger onClick={() => confirm({ member: who?.displayName ?? p.memberId, graph: name ?? p.graphId,
              policy: { ...p, enabled: false }, targetRevision: 0 })}>关闭草稿工具</Button>}
          </div>
        })}
      </>}
    </div>
    {change && <Sensitive client={client} title={change.policy.enabled ? '启用草稿工具' : '关闭草稿工具'}
      danger={change.policy.enabled ? '仅允许该成员提交保存提案。更新策略会撤销旧提案。独立审批后只能替换未发布草稿，不能发布或启动。' : '立即撤销这条策略下所有尚未执行的提案和批准，保留已有回执。'}
      acknowledge={() => client.call('assistantPolicyReview', { policy: change.policy, targetRevision: change.targetRevision })}
      submit={async token => {
        const result = await client.call('assistantPolicyApply', { policy: change.policy, targetRevision: change.targetRevision, token })
        report((result.enabled ? '草稿工具已启用' : '草稿工具已关闭') + ' · 策略修订 ' + result.revision)
        await reload()
      }} close={() => confirm(undefined)}>
      <div>{account.space.name} · {change.member} · 成员修订 {change.policy.memberRevision}</div>
      <div className={s.code}>{change.policy.memberId}</div>
      <div>{change.graph}{change.policy.enabled && ' · 图修订 ' + change.targetRevision}</div>
      <div className={s.code}>{change.policy.graphId}</div>
      <div>{change.policy.tool} · 策略修订 {change.policy.revision}</div>
    </Sensitive>}
  </Panel>
}
