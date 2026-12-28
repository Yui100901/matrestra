import { Tag } from 'antd'
import type { AssistantDraft, GraphDraft } from '../../api/generated'
import s from '../../patterns/Fields.module.css'
import css from './DraftFlow.module.css'

const titles: Record<string, string> = {
  'engine.start': '开始', 'engine.end': '结束', 'engine.wait': '等待', 'engine.parallel': '并行分支',
  'engine.join': '汇合', 'delivery.shell': '执行构建', 'delivery.deploy': '部署到测试机',
}

// Group actual edges, independent of the order of the model's nodes.
// A rejected proposal can still contain unresolved or cyclic dependencies.
function layers(draft: GraphDraft) {
  const remaining = new Set(draft.nodes)
  const done = new Set<string>()
  const rows = []
  while (remaining.size) {
    const ready = [...remaining].filter(n => draft.edges.every(e => e.to !== n.id || done.has(e.from)))
    if (!ready.length) {
      rows.push({ nodes: [...remaining], blocked: true })
      break
    }
    rows.push({ nodes: ready, blocked: false })
    for (const node of ready) {
      remaining.delete(node)
      done.add(node.id)
    }
  }
  return rows
}

export default function DraftFlow({ data }: { data: AssistantDraft }) {
  const { draft } = data
  const rows = layers(draft)
  const serial = new Map(rows.flatMap(row => row.nodes).map((node, index) => [node.id, index + 1]))
  if (!draft.nodes.length) return null
  return <section aria-label="只读流程" className={css.flow}>
    <strong>只读流程 · {draft.nodes.length} 步</strong>
    {rows.map(({ nodes, blocked }, i) => <div key={i}>
      {i > 0 && <div aria-hidden className={css.down}>↓</div>}
      {blocked && <Tag color="warning">依赖不完整，无法确定先后顺序</Tag>}
      <div className={css.line}>
        {nodes.map((node, j) => {
          const incoming = draft.edges.filter(e => e.to === node.id)
          const outgoing = draft.edges.filter(e => e.from === node.id)
          const problems = data.issues.filter(issue => issue.node === node.id)
          return <details key={j} className={css.step}>
            <summary>{serial.get(node.id)} · {node.label || titles[node.type] || node.type}
              {nodes.length > 1 && !blocked && <span className={css.lane}>分支 {j + 1}</span>}
              {node.type === 'engine.join' && <span className={css.lane}>等待 {incoming.length} 路汇合</span>}
              {problems.length > 0 && <Tag color="warning">有待核对项</Tag>}
            </summary>
            <div className={s.muted}>{node.id} · {node.type} v{node.version}</div>
            {incoming.length > 0 && <div>前序步骤　{incoming.map(e => serial.get(e.from) ?? e.from).join('、')}</div>}
            {outgoing.map((e, k) => <div key={k}>下一步　{serial.get(e.to) ?? e.to}{e.when && ' · ' + e.when}</div>)}
            {node.parameters?.map(p => <div key={p.name}>{p.required ? '必填' : '可选'}　{p.label || p.name}</div>)}
            {node.inputs?.map(p => <div key={p.name}>{p.name} · {p.from ? '来自步骤 ' + (serial.get(p.from) ?? p.from) + ' 的 ' + p.port :
              p.value == null ? '待补充' : '已指定'}</div>)}
            {problems.map((v, k) => <div key={k}>{v.field}　{v.reason}</div>)}
          </details>
        })}
      </div>
    </div>)}
  </section>
}
