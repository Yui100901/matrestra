import { useContext } from 'react'
import { Button, Dropdown } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { GraphDraft, GraphNode, StepSpec } from '../../api/generated'
import { productOptions } from '../../api/productPorts'
import { arrange, freeId, nodeOf, title } from './model'
import { profilePin } from './products'
import { dockerInputs, imageSteps } from './dockerSteps'
import { pin, ProjectScope } from './ProjectScope'
import type { ChainScope } from './ProjectScope'
import s from '../../patterns/Fields.module.css'

const presets = [
  ['delivery.shell', 'Shell 构建'], ['delivery.deploy', '部署产物'], ['engine.call', '调用子流'],
  ...imageSteps.filter(([type]) => type !== 'containers.compose'),
  ['engine.wait', '等待'], ['engine.branch', '条件分支'], ['engine.switch', '多路选择'], ['engine.parallel', '并行与汇合'],
  ['engine.concat', '拼接文本'], ['engine.add', '数值相加'], ['engine.greater', '数值比较'],
] as const

// A preset replaces exactly one edge, preserving its original branch label.
// The ordinary catalogue remains available for free placement and manual wiring.
function insert(draft: GraphDraft, index: number, type: string, project?: ChainScope) {
  const edge = draft.edges[index]!
  const nodes = draft.nodes.slice()
  const edges = draft.edges.filter((_, i) => i !== index)
  const create = (kind: string) => {
    const n = nodeOf(freeId({ nodes, edges }, kind.split('.')[1]), kind, 0, 0)
    nodes.push(n)
    return n
  }
  const step = create(type)
  const left = nodes.find(n => n.id === edge.from)
  edges.push({ ...edge, to: step.id })
  if (type === 'engine.parallel' || type === 'engine.branch' || type === 'engine.switch') {
    const branch = type === 'engine.branch'
    const multi = type === 'engine.switch'
    const join = create('engine.join')
    if (branch) step.inputs = [{ name: 'condition', value: 'true' }]
    if (multi) step.inputs = [{ name: 'case', value: 'ok' }]
    for (const first of [true, false]) {
      const wait = create('engine.wait')
      wait.inputs = [{ name: 'seconds', value: '1' }]
      wait.label = multi ? first ? '匹配 ok' : '默认路径' : branch ? first ? '条件成立' : '条件不成立' : first ? '并行 A' : '并行 B'
      edges.push({ from: step.id, to: wait.id, when: multi ? first ? 'ok' : 'default' : branch ? String(first) : undefined }, { from: wait.id, to: join.id })
    }
    edges.push({ from: join.id, to: edge.to })
  } else {
    if (type === 'engine.wait') step.inputs = [{ name: 'seconds', value: '1' }]
    if (type === 'engine.concat' || type === 'engine.add' || type === 'engine.greater') {
      const text = type === 'engine.concat'
      step.inputs = [{ name: 'left', value: text ? 'hello ' : '1' }, { name: 'right', value: text ? 'world' : '1' }]
    }
    if (type === 'delivery.shell') {
      step.inputs = []
      if (project?.profiles.length === 1) step.inputs.push({ name: 'profile', value: pin(project.profiles[0]!) })
      const repo = left?.type === 'engine.start' && left.parameters?.find(p => p.kind === 'repository')
      if (left && repo) step.inputs.push({ name: 'repository', from: left.id, port: repo.name })
    }
    if (project && imageSteps.some(([key]) => key === type)) step.inputs = dockerInputs(type, project, left)
    if (type === 'delivery.deploy') {
      step.inputs = []
      if (project?.targets.length === 1) step.inputs.push({ name: 'target', value: pin(project.targets[0]!) })
      const products = productOptions(project?.profiles.find(p => left && pin(p) === profilePin(left))?.products)
      if (left && products.length === 1) step.inputs.push({ name: 'artifact', from: left.id, port: products[0]!.value })
      const artifacts = left?.parameters?.filter(p => p.kind === 'artifact')
      if (left && artifacts?.length === 1) step.inputs.push({ name: 'artifact', from: left.id, port: artifacts[0]!.name })
    }
    edges.push({ from: step.id, to: edge.to })
  }
  return { id: step.id, draft: arrange({ nodes, edges }) }
}

export default function PresetSteps({ draft, catalog, selected, edit, busy }: {
  draft: GraphDraft; catalog: StepSpec[]; selected?: GraphNode; busy: boolean; edit: (next: GraphDraft, id: string) => void
}) {
  const project = useContext(ProjectScope)
  const ends = draft.nodes.filter(n => n.type === 'engine.end')
  const node = selected ?? (ends.length === 1 ? ends[0] : undefined)
  const before = node?.type === 'engine.end'
  const edges = draft.edges.map((e, i) => ({ ...e, i })).filter(e => (before ? e.to : e.from) === node?.id)
  const choices = presets.filter(([key]) => catalog.some(s => s.type === key && s.version === 1))
  if (!draft.edges.length) return null
  function add(i: number, type: string) {
    const result = insert(draft, i, type, project)
    edit(result.draft, result.id)
  }
  const items = choices.map(([key, label]) => ({
    key, label, disabled: draft.nodes.length + (['engine.branch', 'engine.parallel', 'engine.switch'].includes(key) ? 4 : 1) > 256,
    ...(edges.length === 1 ? { onClick: () => add(edges[0]!.i, key) } : {
      children: edges.map(e => ({ key: key + e.i, label: e.from + (e.when ? ' [' + e.when + '] ' : '') + ' → ' + e.to, onClick: () => add(e.i, key) })),
    }),
  }))
  return <div className={s.actions}>
    <Dropdown trigger={['click']} disabled={busy || !edges.length}
      menu={{ items, style: { maxHeight: 'min(390px, 42dvh)', overflowY: 'auto', overscrollBehavior: 'contain' } }}>
      <Button icon={<PlusOutlined />}>插入预设节点</Button>
    </Dropdown>
    <span className={s.muted}>{node && edges.length ? '在「' + title(node, catalog) + '」' + (before ? '前' : '后') + '自动连线' : '请选择已连接的节点'}</span>
  </div>
}
