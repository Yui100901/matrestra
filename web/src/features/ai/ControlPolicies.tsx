import { useState } from 'react'
import { Alert, Button, Select, Tag } from 'antd'
import type { AssistantControls, ControlImpact, ControlPolicy, ControlTarget } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { Details } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

const flow = 'run_execution_flow'
const options: Record<string, string[]> = {
  run_execution_flow: ['start'], inspect_servers: ['uptime'], execute_command: ['kernel', 'disk'],
}
const actions: Record<string, string> = {
  start: '按已发布默认值计算一次', uptime: '检查运行时长与负载', kernel: '查询内核版本', disk: '查询根分区用量',
}
const names: Record<string, string> = {
  run_execution_flow: '运行纯计算图', inspect_servers: '单机巡检', execute_command: '执行固定只读命令',
}
export const operation = (target: ControlTarget) => names[target.tool] + ' · ' + actions[target.option]
export const keyOf = (p: ControlPolicy) => [p.target.tool, p.memberId, p.target.id, p.target.option].join('.')

type Props = Context & { config: AssistantControls; refresh: () => Promise<void> }
type Plan = { policy: ControlPolicy; impact: ControlImpact; actor: string }

export default function ControlPolicies({ client, account, config, refresh }: Props) {
  const [selected, select] = useState<string>()
  const [option, change] = useState<string>()
  const [id, target] = useState<string>()
  const [member, actor] = useState<string>()
  const [plan, review] = useState<Plan>()
  const [notice, report] = useState('')
  const { run, busy, error, clear } = useAction()
  const entry = config.tools.find(v => v.id === selected) ?? config.tools[0]
  const tool = entry?.id ?? ''
  const choices = options[tool] ?? []
  const command = choices.find(v => v === option) ?? choices[0]
  const scope = [...account.scoped, ...account.permissions]
  const computation = tool === flow
  const read = computation ? scope.includes('engine.read') : scope.includes('nodes.read') && scope.includes('ops.read')
  const graphs = useRead(client, 'graphList', !!tool && computation && read)
  const nodes = useRead(client, 'nodeList', !!tool && !computation && read)
  const choicesForTarget = computation ? graphs.data?.filter(g => g.latest > 0) : nodes.data?.filter(n => n.kind === 'server' && !n.retired)
  const resource = choicesForTarget?.find(v => v.id === id)
  const person = config.members.find(v => v.id === member)
  const current = config.grants.find(({ policy: p }) => p.memberId === member && p.target.id === id &&
    p.target.tool === tool && p.target.option === command)
  function enable() {
    if (!resource || !person || !command) return
    const policy = {
      memberId: person.id, memberRevision: person.revision, revision: current?.policy.revision ?? 0, enabled: true,
      target: { tool, option: command, id: resource.id, revision: resource.revision },
    }
    void run(async () => {
      const impact = await client.call('controlPolicyPreview', policy)
      review({ policy, impact, actor: person.displayName })
    })
  }
  return <Panel title="受限工具策略" extra={<Button onClick={() => { void refresh(); void graphs.reload(); void nodes.reload() }}>刷新可用工具</Button>}>
    <div className={s.stack}>
      <div>默认关闭。每条策略绑定一人、一个目标和一个动作。策略配置人、发起人、复核人必须为不同人员。</div>
      {notice && <Alert type="success" showIcon title={notice} />}
      {error && <Alert type="error" showIcon title={error} />}
      {!entry ? <div className={s.note}>
        <p>没有已启用的工具提供方。请在模块管理核对执行图或运维模块。</p>
        <PageLink to="modules" label="核对已启用模块" />
      </div> : <>
        <div className={s.fields}>
          <label className={s.field}>受限工具
            <Select aria-label="受限工具" value={tool} options={config.tools.map(t => ({ value: t.id, label: t.label }))}
              onChange={v => { select(v); change(undefined); target(undefined) }} />
          </label>
          <label className={s.field}>允许动作
            <Select aria-label="允许动作" value={command} options={choices.map(value => ({ value, label: actions[value] }))} onChange={change} />
          </label>
          <label className={s.field}>授权成员
            <Select aria-label="授权成员" value={person?.id} placeholder="选择有提案权限的成员" onChange={actor}
              options={config.members.map(v => ({ value: v.id, label: v.displayName + ' · ' + v.id.slice(-6) }))} />
          </label>
          <label className={s.field}>授权目标
            <Select aria-label="授权目标" value={resource?.id} disabled={!read} onChange={target}
              placeholder={computation ? '选择已发布的图' : '选择一台服务器'}
              options={choicesForTarget?.map(v => ({ value: v.id, label: v.name + ' · 修订 ' + v.revision }))} />
          </label>
        </div>
        <div className={s.note}>
          <Tag color="orange">高风险 · 逐次复核</Tag><span className={s.code}>{entry.id} · v{entry.version}</span>
          <p>{computation ? '仅允许名为 start 的单一手动入口，全部输入使用已发布默认值。无等待、外部步骤或下游联动。' :
            '仅使用内置诊断动作。提交时核对主机指纹与个人凭据，禁止传入命令文本、参数或批量目标。'}</p>
          {!config.members.length && <p>没有可选发起人。请为其他成员分配「提议并执行助手受限操作」（ai.request）。</p>}
          {!read ? <p>你需有{computation ? '执行图读取权（engine.read）' : '节点与运维读取权（nodes.read、ops.read）'}才能选择目标。</p> :
            choicesForTarget?.length === 0 && <p>{computation ? '没有可见的已发布执行图。请先发布符合条件的图。' : '没有可见的在用服务器。请先登记服务器并核对 SSH 接入。'}</p>}
          <details>
            <summary>核对发起人与复核人的权限</summary>
            <p>发起人需有受限操作提案权（ai.request），以及{computation ? '目标图读取和运行权（engine.read、engine.run）' :
              '服务器与运维读取、执行命令、SSH 读取和使用、凭据使用权（nodes.read、ops.read、ops.command、ssh.read、ssh.use、vault.use）'}。</p>
            <p>另一名成员需有独立复核权（ai.review）和相应的目标读取权。启用策略不会授予这些权限。</p>
          </details>
          <div className={s.actions}>
            <Button type="primary" disabled={busy || !person || !resource || !!current?.active} onClick={enable}>
              {current?.active ? '此项已启用' : '启用受限工具'}
            </Button>
            <PageLink to="grants" label="核对受限操作授权" />
            <PageLink to={computation ? 'engine' : 'ops'} label="查看业务目标" />
          </div>
        </div>
        {(graphs.error || nodes.error) && <Alert type="warning" showIcon title={graphs.error || nodes.error} />}
      </>}
      {config.grants.map(({ policy: p, impact, active }) => {
        const who = config.members.find(m => m.id === p.memberId)?.displayName ?? p.memberId
        return <div className={s.row} key={keyOf(p)}>
          <div className={s.grow}>
            <Tag color={active ? 'green' : undefined}>{active ? '已启用' : p.enabled ? '需重新复核' : '已关闭'}</Tag>
            <strong>{operation(p.target)}</strong>
            <div>{who} · {impact.name} · 策略修订 {p.revision}</div>
            <div className={s.code}>{p.memberId} / {p.target.id}</div>
          </div>
          {p.enabled && <Button danger disabled={busy} onClick={() => { clear(); review({ policy: { ...p, enabled: false }, impact, actor: who }) }}>关闭受限工具</Button>}
        </div>
      })}
      <details>
        <summary>未开放的高风险工具</summary>
        <p>组件初始化和镜像变更涉及安装或生产状态，仍由受保护的交付流程处理。助手不能发布源分支，也没有向外部仓库创建拉取请求的写权限。</p>
      </details>
    </div>
    {plan && <Sensitive client={client} title={plan.policy.enabled ? '确认启用受限工具' : '确认关闭受限工具'}
      danger={plan.policy.enabled ? '允许该成员申请指定操作。发起人仍需原业务权限和独立复核。更新策略将撤销尚未执行的关联提案。' :
        '撤销尚未执行的提案及已有批准。已受理作业继续由原业务模块处理。'}
      close={() => review(undefined)}
      {...(plan.policy.enabled ? {
        unchanged: async () => JSON.stringify(await client.call('controlPolicyPreview', plan.policy)) === JSON.stringify(plan.impact),
        verify: proof => client.call('controlPolicyReview', { policy: plan.policy, proof }),
      } : { acknowledge: () => client.call('controlPolicyReview', { policy: plan.policy }) })}
      submit={async token => {
        const r = await client.call('controlPolicyApply', { policy: plan.policy, token })
        report(r.active ? '已启用受限工具' : '已关闭受限工具')
        await refresh()
      }}>
      <Details values={[
        ['成员', plan.actor + ' · ' + plan.policy.memberId], ['成员修订', String(plan.policy.memberRevision)],
        ['目标', [plan.impact.name, plan.policy.target.id].filter(Boolean).join(' · ')], ['目标修订', String(plan.policy.target.revision)],
        ['动作', operation(plan.policy.target)], ['策略修订', String(plan.policy.revision)],
      ]} />
      {plan.policy.enabled && <p>{plan.impact.published ? '发布版本 ' + plan.impact.published + '，共 ' + plan.impact.steps +
        ' 步。只用默认输入计算，不触发下游。' : '执行时使用发起人的 SSH 身份，仅能在此主机执行指定的只读动作。'}</p>}
    </Sensitive>}
  </Panel>
}
