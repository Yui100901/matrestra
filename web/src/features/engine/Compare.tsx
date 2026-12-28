import CopyableID from '../../patterns/CopyableID'
import type { GraphDraft, GraphNode } from '../../api/generated'
import { displayNode } from './environmentPlan'
import { channels } from './model'
import s from '../../patterns/Fields.module.css'
import c from './Editor.module.css'

export default function Compare({ before, draft }: { before?: GraphDraft; draft: GraphDraft }) {
  const previous = new Map((before?.nodes ?? []).map(n => [n.id, n]))
  const next = new Map(draft.nodes.map(n => [n.id, n]))
  const changed = draft.nodes.filter(n => JSON.stringify(previous.get(n.id)) !== JSON.stringify(n))
  const deleted = Array.from(previous.values()).filter(n => !next.has(n.id))
  const edges = (v?: GraphDraft) => (v?.edges ?? []).map(e => e.from + ' → ' + e.to + (e.when ? ' · ' + e.when : ''))
  const a = edges(before), b = edges(draft)
  const node = (n: GraphNode) => <pre className={c.code}>{displayNode(n)}</pre>
  return <div className={s.stack}>
    <strong>{draft.nodes.length} 个节点 · {draft.edges.length} 条连线</strong>
    {draft.nodes.filter(n => n.type === 'engine.start').map(n =>
      <div className={s.note} key={n.id}>入口 {n.id}　{n.sources?.map(v => channels[v] ?? v).join('、') || '暂停'}
        {n.parameters?.map(p => p.setting && <div key={p.name}>
          {p.name} 固定配置 v{p.setting.version} · <CopyableID value={p.setting.id} label="复制配置编号" />
        </div>)}
      </div>)}
    {changed.map(n => <details key={n.id}>
      <summary>{previous.has(n.id) ? '修改' : '新增'}　{n.id} · {n.type}</summary>
      {previous.has(n.id) && <>原配置{node(previous.get(n.id)!)}</>}
      新配置{node(n)}
    </details>)}
    {deleted.map(n => <details key={n.id}><summary>删除　{n.id}</summary>{node(n)}</details>)}
    {a.map((edge, i) => !b.includes(edge) && <div className={c.issue} key={'r' + i}>移除连线　{edge}</div>)}
    {b.map((edge, i) => !a.includes(edge) && <div key={'a' + i}>新增连线　{edge}</div>)}
    {!changed.length && !deleted.length && <span>节点配置一致</span>}
    {a.length > 1 && a.length === b.length && a.every(v => b.includes(v)) && a.some((v, i) => b[i] !== v) && <div>连线顺序有变化</div>}
  </div>
}
