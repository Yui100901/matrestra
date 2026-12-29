import { useState } from 'react'
import { Button, Input, Select } from 'antd'
import type { GraphDraft, GraphEdge, GraphNode, StepSpec } from '../../api/generated'
import { conditionName, connectionIssue, writeConnection } from './connections'
import type { Connection } from './connections'
import { title } from './model'
import s from '../../patterns/Fields.module.css'
import c from './Editor.module.css'

export function ConditionField({ node, value, change }: { node: GraphNode; value: string; change: (when: string) => void }) {
  const branch = node.type === 'engine.branch'
  if (node.type === 'engine.switch') return <label className={s.field}>分支值
    <Input aria-label="分支值" value={value} onChange={e => change(e.target.value)} placeholder="分支值或 default" />
  </label>
  return <label className={s.field}>连线条件
    <Select aria-label="连线条件" placeholder="选择条件" value={branch && !value ? undefined : value} onChange={change}
      options={(branch ? ['true', 'false'] : ['', 'partial']).map(v => ({ value: v, label: conditionName(node, v) }))} />
  </label>
}

export default function ConnectionInspector({ draft, selection, catalog, choose, apply }: {
  draft: GraphDraft; selection: Connection; catalog: StepSpec[]; choose: (id: string) => void
  apply: (next: GraphDraft, selected?: GraphEdge) => void
}) {
  const { from, to, edge } = selection
  const [when, condition] = useState(edge?.when ?? '')
  const source = draft.nodes.find(n => n.id === from), target = draft.nodes.find(n => n.id === to)
  const next = { from, to, when: when || undefined }
  const issue = source && target ? connectionIssue(draft, next, edge) : ''
  const unchanged = edge && (edge.when ?? '') === when
  const outgoing = draft.edges.filter(e => e.from === from)
  const opposite = edge && source?.type === 'engine.branch' && outgoing.length === 2 &&
    (edge.when === 'true' || edge.when === 'false') && outgoing.find(e => e.when === (edge.when === 'true' ? 'false' : 'true'))
  const endpoint = (node?: GraphNode) => node
    ? <Button type="link" size="small" onClick={() => choose(node.id)} title={title(node, catalog)}>{node.id}</Button>
    : <span className={s.muted}>待选择</span>
  return <section className={c.connection} aria-label="连线属性">
    <div className={s.row}>
      <strong className={s.grow}>{edge ? '连线属性' : '新建连线'}</strong>
      <Button size="small" onClick={() => choose('')}>{edge ? '取消选中' : '取消连线'}</Button>
    </div>
    <div className={c.endpoints}>{endpoint(source)}<span>→</span>{endpoint(target)}</div>
    {source && target ? <>
      <ConditionField node={source} value={when} change={condition} />
      {issue && <span role="status" className={s.problem}>{issue}</span>}
      {source.type === 'engine.switch' && <span className={s.muted}>用 default 指定未匹配时的路径。</span>}
      <div className={s.actions}>
        <Button type="primary" disabled={!!issue || !!unchanged} onClick={() => apply(writeConnection(draft, next, edge), next)}>
          {edge ? '应用条件' : '添加连线'}
        </Button>
        {edge && <Button danger onClick={() => apply(writeConnection(draft, undefined, edge))}>删除连线</Button>}
        {edge && opposite && <Button onClick={() => {
          const swapped = { ...edge, when: opposite.when }
          apply({ ...draft, edges: draft.edges.map(e => e === edge ? swapped : e === opposite ? { ...e, when: edge.when } : e) }, swapped)
        }}>交换成立与不成立</Button>}
      </div>
      <span className={s.muted}>连线决定执行顺序。数据输入请在目标节点绑定。</span>
    </> : <span role="status">点击{source ? '目标节点左侧的入口' : '上游节点右侧的出口'}，按 Esc 取消。</span>}
  </section>
}
