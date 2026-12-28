import { useEffect, useState } from 'react'
import { Button, Select, Tag } from 'antd'
import type { GraphDraft, GraphNode, GraphRecord, GraphRun, RunDetail } from '../../api/generated'
import type { Client } from '../../api/client'
import { portName } from '../../api/productPorts'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { runStatus } from '../../patterns/runStatus'
import { useQuery } from '../../patterns/useQuery'
import type { ChainScope } from './ProjectScope'
import { title } from './model'
import Canvas from './Canvas'
import { stepReason } from './runEvidence'
import { imageSteps } from './dockerSteps'
import RetryDeployment from './RetryDeployment'
import { retrySource } from './retry'
import s from '../../patterns/Fields.module.css'

const abnormal = new Set(['failed', 'review', 'timeout'])
const identifier = /^[A-Z2-7]{26}$/
const route = (project: string, chain: string, run: string) => ({ project, tab: 'delivery', panel: 'chains', chain, run })

export function ProjectRunLinks({ project, current, client, previous }: { project: ChainScope; current: GraphRun; client: Client; previous?: string }) {
  const parent = useQuery(client, 'graphProgress', { id: current.parent }, identifier.test(current.parent) &&
    ['UPSTREAM', 'FLOW_CALL'].includes(current.source))
  const run = parent.data?.run
  return <>
    <PageLink to="projects" params={{ ...route(project.id, current.graphId, current.id), version: String(current.version) }}
      label="本次运行固定链接" newTab />
    {current.source === retrySource && identifier.test(current.parent) &&
      <PageLink to="projects" params={{ ...route(project.id, current.graphId, current.parent), version: String(current.version) }}
        label="查看原发布批次" newTab />}
    {current.source === retrySource && previous && previous !== current.parent && identifier.test(previous) &&
      <PageLink to="projects" params={{ ...route(project.id, current.graphId, previous), version: String(current.version) }}
        label="查看上次补发" newTab />}
    {run && run.id === current.parent && project.graphs.some(g => g.id === run.graphId) &&
      <PageLink to="projects" params={route(project.id, run.graphId, run.id)} label="查看上级运行" newTab />}
  </>
}

// Intermediate outputs are intentionally private. Resolve children through
// their independently authorized histories, never by exposing call outputs.
function ChildRuns({ client, graph, project, parent }: { client: Client; graph: string; project: ChainScope; parent: string }) {
  const [before, page] = useState<string[]>([])
  const history = useQuery(client, 'graphHistoryPage', { id: graph, parent, before: before.at(-1) })
  const older = history.data?.items.at(-1)?.id
  const rows = history.data?.items.filter(r => r.graphId === graph && r.parent === parent && r.source === 'FLOW_CALL')
  const active = rows?.some(r => r.status === 'running')
  useEffect(() => {
    if (!active) return
    const timer = window.setTimeout(history.reload, 2000)
    return () => window.clearTimeout(timer)
  }, [active, history.data])
  return <div className={s.actions}>
    <strong>子流 · {project.graphs.find(g => g.id === graph)?.name}</strong>
    {history.error || rows && !rows.length && '未找到对应的子运行。'}
    {rows?.map(r => <span key={r.id}>{r.entry} · {runStatus(r.status)}{' '}
      <PageLink to="projects" params={route(project.id, graph, r.id)} label="查看子流运行" newTab /></span>)}
    {!!before.length && <Button onClick={() => page(before.slice(0, -1))}>较新的子运行</Button>}
    {older && history.data?.more && <Button onClick={() => page([...before, older])}>更早的子运行</Button>}
  </div>
}

function LinkedOutput({ project, node, name, value }: {
  project: ChainScope; node?: GraphNode; name: string; value: string
}) {
  if (!node || !identifier.test(value)) return null
  if (node.outputs?.some(v => v.name === name && v.kind === 'artifact')) {
    return <PageLink to="projects" params={{ project: project.id, tab: 'delivery', panel: 'artifacts', artifact: value }}
      label={'查看产物 · ' + (portName(name) ?? name)} newTab />
  }
  return null
}

export default function ProjectRunSteps({ client, project, detail, base, draft, started }: {
  client: Client; project: ChainScope; detail: RunDetail; base: GraphRecord; draft?: GraphDraft
  started: (operation: string, next: GraphRun) => void
}) {
  const [map, display] = useState(false)
  const { params } = useNavigation()
  const requested = params.get('run') === detail.run.id ? params.get('attempt') : null
  const attempt = requested ? detail.attempts.find(a => a.operation === requested) : undefined
  const [selection, choose] = useState<string | undefined>(attempt?.node)
  const [failures, only] = useState(false)
  const states = new Map(detail.steps.map(v => [v.node, v.status]))
  const affected = detail.steps.filter(v => abnormal.has(v.status))
  const nodes = new Map(draft?.nodes.map(n => [n.id, n]))
  const children = new Set(draft?.nodes.flatMap(n => {
    if (n.type !== 'engine.call' || states.get(n.id) !== 'success') return []
    const id = n.inputs?.find(i => i.name === 'graph')?.value
    return id && project.graphs.some(g => g.id === id) ? [id] : []
  }))
  const jobs = [...new Map(detail.attempts.map(a => [a.operation, a])).values()]
  const selected = selection && states.has(selection) ? selection : undefined
  const rows = failures ? affected : detail.steps.filter(v => !selected || v.node === selected)
  const names = (id: string) => {
    const node = nodes.get(id)
    return node ? title(node, project.catalog) + ' · ' + id : id
  }
  function focus(id?: string) { only(false); choose(id) }
  return <section className={s.stack} aria-label="运行步骤">
    {requested && (!attempt || !states.has(attempt.node)) && <div role="alert" className={s.problem}>
      本次运行没有对应的执行尝试，请核对运行和步骤。
    </div>}
    {[...children].map(id => <ChildRuns key={id} client={client} graph={id} project={project} parent={detail.run.id} />)}
    <div className={s.actions}>
      <strong className={s.grow}>节点执行 · 成功 {detail.steps.filter(v => v.status === 'success').length} / {detail.steps.length}</strong>
      {!!affected.length && <Button size="small" danger onClick={() => { choose(undefined); only(!failures) }}>
        {failures ? '显示全部' : '只看异常 · ' + affected.length}</Button>}
      {draft && <Button size="small" onClick={() => display(!map)}>{map ? '收起运行图' : '查看运行图'}</Button>}
    </div>
    {map && draft && <Canvas draft={draft} catalog={project.catalog} states={states} selected={selected} choose={focus} />}
    <div className={s.actions}>
      <Select className={s.grow} aria-label="查看运行节点" showSearch={{ optionFilterProp: 'label' }} allowClear
        placeholder={failures ? '异常节点' : '全部节点'} value={selected} onChange={focus}
        options={detail.steps.map(v => ({ value: v.node, label: runStatus(v.status) + ' · ' + names(v.node) }))} />
      {(selected || failures) && <Button size="small" onClick={() => focus()}>全部节点</Button>}
    </div>
    <div>{rows.map(v => {
      const step = nodes.get(v.node)
      const attempts = jobs.filter(a => a.node === v.node)
      const image = imageSteps.some(([key]) => key === step?.type)
      const build = step?.type === 'delivery.shell'
      const deploy = step?.type === 'delivery.deploy'
      const sources = step?.inputs?.filter(i => i.from && states.has(i.from)) ?? []
      return <article className={s.row} key={v.node} aria-label={'运行详情 · ' + v.node}>
        <div className={s.grow}>
          <strong>{names(v.node)}</strong>{' '}
          <Tag color={abnormal.has(v.status) ? 'red' : v.status === 'success' ? 'green' : 'default'}>{runStatus(v.status)}</Tag>
          {v.reason && <div>{stepReason(v.reason, v.iteration)}</div>}
          {v.dueAt > 0 && <div>计划恢复 · {new Date(v.dueAt).toLocaleString()}</div>}
          {step?.type === 'engine.call' && v.status === 'success' && <div>子流已启动，完成状态请查看子流运行记录。</div>}
          {!!sources.length && <div className={s.actions}>上游输入
            {sources.map(i => <Button key={i.name} type="link" size="small" onClick={() => focus(i.from)}>
              {i.from}.{i.port} → {i.name}</Button>)}
          </div>}
          {v.outputs?.map(o => <div className={s.code} key={o.name}>{o.name} = {JSON.stringify(o.value)}{' '}
            <LinkedOutput project={project} node={step} name={o.name} value={o.value} /></div>)}
        </div>
        <div className={s.actions}>
          {(build || deploy) && attempts.map(a => project.renderAttempt(a, detail.run.id, build))}
          {deploy && attempts.filter(a => a.retryRunId || a.retryCandidate).map(a =>
            <RetryDeployment key={a.operation} client={client} project={project} run={detail.run}
              target={step.inputs?.find(v => v.name === 'target')?.value ?? undefined}
              current={detail.run.version === base.latest} attempt={a} started={started} />)}
          {image && attempts.map(a => <PageLink key={a.operation} to="images"
            params={{ project: project.id, operation: a.operation, view: 'records' }}
            label={(step?.type === 'containers.dockerfile' ? 'Dockerfile 构建日志' : '镜像操作') + ' · 第 ' + a.iteration + ' 次'} newTab />)}
          {abnormal.has(v.status) && (build || deploy) && <PageLink to="projects" params={{ project: project.id, tab: 'delivery', panel: build ? 'repos' : 'services' }}
            label={build ? '核对项目仓库' : '核对部署服务'} newTab />}
          {base.draft.nodes?.some(n => n.id === v.node && n.type === step?.type) &&
            <PageLink to="projects" params={{ project: project.id, tab: 'delivery', panel: 'chains', chain: base.id, step: v.node }}
              newTab label={'定位草稿节点 · ' + v.node} />}
        </div>
      </article>
    })}</div>
  </section>
}
