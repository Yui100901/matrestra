import { Alert, Button, Select, Tag } from 'antd'
import type { AssistantDraft, AssistantPlan } from '../../api/generated'
import type { Client } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import DraftFlow from './DraftFlow'
import s from '../../patterns/Fields.module.css'

const methods = { template: '离线模板', model: '模型建议', combined: '模板与模型组合' }
const rules: Record<string, string> = { must: '必须', forbidden: '禁止', unknown: '未知', upstream: '上游已完成' }
const labels: Record<string, string> = {
  build: '构建', deploy: '测试机部署', notify: '失败通知', parallel: '并行', wait: '等待',
  primary: '主产物', secondary: '次产物', publish: '发布', production: '生产写入',
  trigger: '自动触发', permission: '权限变更', command: '自定义命令',
}
const grants: Record<string, string> = { granted: '已授权', missing: '缺少授权', check_target: '须按实际目标核对' }
export const blankPlan: AssistantPlan = { method: 'template', graphId: '', graphRevision: 0 }

export function DraftOptions({ client, create, read, models, plan, change, busy }: {
  client: Client; create: boolean; read: boolean; models: boolean; plan: AssistantPlan
  change: (p: AssistantPlan) => void; busy: boolean
}) {
  const list = useRead(client, 'graphList', read)
  const graphs = list.data ?? []
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>生成方式
        <Select aria-label="生成方式" value={plan.method} disabled={busy}
          options={Object.entries(methods).map(([value, label]) => ({ value, label, disabled: !models && value !== 'template' }))}
          onChange={method => change({ ...plan, method })} />
      </label>
      <label className={s.field}>核对目标图
        <Select aria-label="核对目标图" disabled={busy} placeholder="选择执行图及修订"
          value={plan.graphId || (create ? '' : undefined)}
          options={[...(create ? [{ value: '', label: '仅预览，不指定原图' }] : []),
            ...graphs.map(g => ({ value: g.id, label: g.name + ' · 修订 ' + g.revision }))]}
          onChange={id => {
            const row = graphs.find(g => g.id === id)
            change({ method: plan.method, graphId: id, graphRevision: row?.revision ?? 0 })
          }} />
      </label>
    </div>
    {list.error && <Alert type="warning" title={list.error} />}
    {read && <div><Button disabled={busy} onClick={() => { change({ ...blankPlan, method: plan.method }); void list.reload() }}>刷新目标修订</Button></div>}
    {plan.method !== 'template' && <div className={s.muted}>
      仅发送本轮要求与可用的步骤契约和输入槽。组合方式还会发送模板。预览不会保存、发布、启动或启用触发器。
    </div>}
  </div>
}

export function DraftReport({ data, reviewing = false }: { data: AssistantDraft; reviewing?: boolean }) {
  const { plan, draft } = data
  return <div className={s.stack}>
    <div>{methods[plan.method as keyof typeof methods]} · {plan.graphId ? '目标 ' + plan.graphId + ' · 修订 ' + plan.graphRevision : '独立预览'}</div>
    <Alert type={data.valid ? 'success' : 'warning'} showIcon
      title={!data.valid ? '草稿仍有缺项，不能提交保存' : reviewing ? '提案生成时已通过编译与要求检查' : '编译与要求检查通过，尚未保存'}
      description={[...data.problems, ...data.issues.map(i => [i.node, i.field, i.reason].filter(Boolean).join(' · '))]
        .map((message, index) => <div key={index}>{message}</div>)} />
    <DraftFlow data={data} />
    {Object.entries(rules).map(([key, label]) => {
      const entries = data.requirements.filter(r => r.rule === key)
      return entries.length > 0 && <div className={s.actions} key={key}>
        <strong>{label}</strong>
        {entries.map(r => <Tag key={r.key} color={(r.rule === 'must') !== r.observed ? 'orange' : undefined}>
          {labels[r.key]}{r.observed ? ' · 已包含' : ''}
        </Tag>)}
      </div>
    })}
    {Object.entries({ 必要输入: data.inputs, 目标和绑定: data.targets, 并行分支: data.branches, 产物流向: data.flows })
      .map(([title, items]) => <div key={title}>
        <strong>{title}</strong>
        {!items.length ? ' · 无' : items.map((item, i) => <div className={s.code} key={i}>{item}</div>)}
      </div>)}
    <div>
      <strong>授权差异</strong>
      {data.grants.map(g => <div key={g.permission} className={s.code}>{g.permission} · {grants[g.state]}</div>)}
      <div className={s.muted}>以上为生成建议时发起成员的授权快照。步骤所需资源在实际操作时仍需逐项授权。</div>
    </div>
    <details>
      <summary>查看 {draft.nodes.length} 个步骤和 {draft.edges.length} 条连线</summary>
      <div className={s.muted}>技术明细 · JSON</div>
      <pre className={s.wrap}>{JSON.stringify(draft, null, 2)}</pre>
    </details>
  </div>
}
