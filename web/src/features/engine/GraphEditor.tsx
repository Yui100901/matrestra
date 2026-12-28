import { useContext, useEffect, useRef, useState } from 'react'
import { Alert, Button, Dropdown, Grid, Input, Modal, Select } from 'antd'
import { ArrowLeftOutlined, DownOutlined, PlusOutlined, RedoOutlined, UndoOutlined } from '@ant-design/icons'
import type { GraphDraft, GraphEdge, GraphIssue, GraphPlan, GraphRecord, GraphRule, GraphSummary, PublishedGraph, StepSpec } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { Failure } from '../../api/client'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import { useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import type { Context } from '../account/Workspace'
import EditorModal from '../../patterns/EditorModal'
import Canvas from './Canvas'
import ConnectionInspector from './ConnectionInspector'
import { writeConnection } from './connections'
import type { Connection } from './connections'
import Compare from './Compare'
import Inspector from './Inspector'
import { useEnvironmentReview } from './EnvironmentReview'
import { environmentReviewPlan } from './environmentPlan'
import { PinnedInputs } from './Ports'
import Runs from './Runs'
import PresetSteps from './PresetSteps'
import ProjectTemplates from './ProjectTemplates'
import { ProjectScope, targetLabel } from './ProjectScope'
import { projectPlan } from './projectPlan'
import { StackReview } from './ComposeDetails'
import { hostLabel, imagePlan } from './dockerSteps'
import { append, arrange, blank, freeId, initial, nodeOf, replace, specFor, templates, title, transition } from './model'
import s from '../../patterns/Fields.module.css'
import c from './Editor.module.css'

function normalized(record: GraphRecord) {
  return { ...record, draft: { nodes: record.draft.nodes ?? [], edges: record.draft.edges ?? [] } }
}

type Review = { plan: GraphPlan; prior?: PublishedGraph; affected: GraphRule[] }
type Props = { context: Context; initialRecord: GraphRecord; catalog: StepSpec[]; create: boolean; firstRelease?: boolean; close: () => void }

export default function GraphEditor({ context, initialRecord, catalog, create, firstRelease, close }: Props) {
  const project = useContext(ProjectScope)
  const { hasReturn, localReturn, replaceQuery, params } = useNavigation()
  const requestedStep = project && params.getAll('step').length === 1 ? params.get('step') : undefined
  const destination = initialRecord.draft.nodes.find(n => n.id === requestedStep)
  function link(id: string) {
    replaceQuery(q => { q.delete('run'); q.delete('rule'); q.delete('step'); q.set(project ? 'chain' : 'graph', id) })
  }
  const wide = Grid.useBreakpoint().xl
  const directory = !!project || !hasReturn || !initialRecord.id
  useEffect(() => {
    localReturn(directory)
    return () => localReturn(false)
  }, [directory, localReturn])
  const { client, account } = context
  const [requestId, renew] = useState(newRequestId)
  const [base, saved] = useState(initialRecord)
  const [h, set] = useState(() => initial(initialRecord))
  const [selection, choose] = useState<string | Connection>(destination?.id ?? '')
  const selected = typeof selection === 'string' ? selection : ''
  const wire = typeof selection === 'string' ? undefined : selection
  const sidebar = useRef<HTMLElement>(null)
  useEffect(() => { sidebar.current?.scrollTo(0, 0) }, [selection])
  const [step, select] = useState<string>()
  const [fit, frame] = useState(0)
  const [template, pick] = useState<number>()
  const [flow, showFlow] = useState(false)
  const addFlow = project?.renderFlowTemplate ? () => showFlow(true) : undefined
  const [issues, report] = useState<GraphIssue[]>([])
  const [conflict, stale] = useState<GraphRecord>()
  const [review, preview] = useState<Review>()
  const layers = useEnvironmentReview(client, environmentReviewPlan(review?.plan.draft, project?.id ?? base.projectId ?? '', project))
  const operations = project && review ? projectPlan(review.plan.draft.nodes, project) : []
  const dockerSteps = project && review ? imagePlan(review.plan.draft.nodes, project) : []
  const [runs, activity] = useState(false)
  const [notice, announce] = useState(requestedStep ? destination ? '已定位当前草稿中的节点 ' + requestedStep + '，请与实际运行版本核对。' : '当前草稿已找不到对应的历史节点。' : '')
  const { run, busy, error, clear } = useAction()
  const { name, draft } = h.current
  const n = draft.nodes.find(n => n.id === selected)
  const dirty = name !== base.name || JSON.stringify(draft) !== JSON.stringify(base.draft)
  const canEdit = base.actions.includes('engine.edit')
  const publishable = base.id && !dirty && base.actions.includes('engine.publish') && base.versions[0]?.revision !== base.revision
  const candidate = template != null ? templates[template] : undefined
  const fragment = candidate?.create()
  const empty = !draft.nodes.length
  const start = catalog.find(step => step.type === 'engine.start')
  const choices = empty && start ? [start, ...catalog.filter(spec => spec !== start)] : catalog
  const invalid = new Set(issues.map(v => v.node))
  const discard = useDraft(dirty)
  const requested = useRef(false)
  useEffect(() => {
    if (!firstRelease || requested.current || initialRecord.latest) return
    requested.current = true
    preflight()
  }, [firstRelease, initialRecord.latest])
  function change(value: Parameters<typeof transition>[1]) {
    if (busy || !canEdit) return
    if (wire) choose('')
    set(v => transition(v, value)); report([]); announce(''); clear()
  }
  function edit(next: GraphDraft, resize = false) {
    change({ name, draft: next })
    if (resize) frame(v => v + 1)
  }
  function applyWire(next: GraphDraft, edge?: GraphEdge) {
    if (busy || !canEdit || next === draft) return
    edit(next)
    if (edge) choose({ from: edge.from, to: edge.to, edge })
  }
  function selectWire(value?: Connection) {
    if (busy || !canEdit) return
    if (value?.from && value.to && !value.edge) {
      const edge = { from: value.from, to: value.to }
      const next = writeConnection(draft, edge)
      // An ordinary connection is complete. A branch needs an explicit
      // condition, and invalid pairs stay local to the inspector.
      if (next !== draft) return applyWire(next, edge)
    }
    choose(value ?? '')
  }
  function leave() {
    if (dirty) discard(close, '返回目录将丢失当前执行图的未保存修改。', '放弃并返回')
    else close()
  }
  async function load(id: string) {
    return normalized(await client.call('graphDetail', { id, version: 0 }))
  }
  async function record(summary: GraphSummary) {
    const r = account.scoped.includes('engine.read') ? await load(summary.id) : { ...blank(), ...summary, draft, actions: [] }
    link(summary.id)
    saved(r); set(initial(r)); stale(undefined); report([])
    announce('草稿已保存 · 修订 ' + r.revision)
  }
  function command(work: () => Promise<void>) {
    if (wire) choose('')
    announce('')
    void run(async () => {
      try { await work() }
      catch (err) {
        if (err instanceof Failure && err.status === 409 && base.id) { preview(undefined); stale(await load(base.id)) }
        else throw err
      }
    })
  }
  function save(copy = false) {
    command(async () => {
      const isNew = copy || !base.id
      const summary = await client.call('graphSave', isNew
        ? { id: '', revision: 0, name, draft, requestId, projectId: project?.id }
        : { id: base.id, revision: base.revision, name, draft })
      await record(summary)
      if (isNew) renew(newRequestId())
    })
  }
  function preflight() {
    command(async () => {
      if (draft.nodes.some(n => n.type.startsWith('delivery.') || n.type.startsWith('containers.'))) project?.refresh()
      const checked = await client.call('graphPreview', { id: base.id, revision: base.revision, name, draft })
      report(checked.issues)
      if (!checked.plan) { choose(checked.issues[0]?.node ?? ''); return }
      const prior = base.latest ? await client.call('graphVersion', { id: base.id, version: base.latest }) : undefined
      const affected = base.latest ? (await client.call('graphRules', { id: base.id, version: base.latest })).rules
        .filter(r => r.enabled && r.spec.version === base.latest) : []
      preview({ plan: checked.plan, prior, affected })
    })
  }
  function publish() {
    if (!review || !publishable || layers.blocked) return
    command(async () => {
      const result = await client.call('graphPublish', { id: base.id, revision: base.revision, digest: review.plan.digest })
      preview(undefined)
      const fresh = await load(base.id)
      saved(fresh); set(initial(fresh))
      announce('已发布 v' + result.version + '，自动化规则需单独启用。')
      if (project && fresh.actions.includes('engine.run')) activity(true)
    })
  }
  function insert(spec = catalog.find(v => v.type + '@' + v.version === step)) {
    if (!spec || !canEdit || busy || draft.nodes.length >= 256) return
    const id = freeId(draft, spec.type.split('.')[1] ?? 'step')
    const last = draft.nodes.at(-1)
    const added = nodeOf(id, spec.type, last ? last.x + 240 : 0, last?.y ?? 0, spec.version)
    edit({ ...draft, nodes: [...draft.nodes, added] }, true)
    choose(id)
  }
  const tools = [
    ...canEdit ? [
      { key: 'undo', label: '撤销', icon: <UndoOutlined aria-hidden="true" />, disabled: !h.past.length || busy, onClick: () => change('undo') },
      { key: 'redo', label: '重做', icon: <RedoOutlined aria-hidden="true" />, disabled: !h.future.length || busy, onClick: () => change('redo') },
      { key: 'template', label: '追加模板', disabled: busy, onClick: addFlow ?? (() => pick(0)) },
      { key: 'arrange', label: '自动排布', disabled: empty || busy, onClick: () => edit(arrange(draft), true) },
    ] : [],
    ...canEdit && base.replaced ? [{
      key: 'restore', label: '取回替换前草稿', disabled: dirty || busy || !!conflict,
      onClick: () => {
        if (!base.replaced) return
        const prior = base.replaced.draft
        choose('')
        edit({ nodes: prior.nodes ?? [], edges: prior.edges ?? [] }, true)
        announce('已取回修订 ' + base.replaced.revision + ' 到当前画布。核对后保存草稿才会写入新修订。')
      },
    }] : [],
    ...base.latest && !project ? [{ key: 'runs', label: '运行与规则', disabled: busy, onClick: () => activity(true) }] : [],
  ]
  return <div className={c.frame} data-workspace="canvas" onKeyDown={event => {
    if (event.key === 'Escape' && wire && !event.defaultPrevented && !(event.target as Element).closest('[role=dialog], [aria-expanded=true]')) {
      event.stopPropagation()
      choose('')
      return
    }
    if (!canEdit || !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'z') return
    if ((event.target as Element).closest('input, textarea, [contenteditable], [role=dialog]')) return
    event.preventDefault()
    change(event.shiftKey ? 'redo' : 'undo')
  }}>
    <div className={c.toolbar}>
      {directory && <Button aria-label={project ? '返回项目执行链' : '返回目录'} title={project ? '返回项目执行链' : '返回目录'}
        icon={<ArrowLeftOutlined aria-hidden="true" />} disabled={busy} onClick={leave} />}
      <div className={c.identity}>
        <Input aria-label="执行图名称" placeholder="执行图名称" maxLength={100} readOnly={!canEdit || busy}
          value={name} onChange={e => change({ draft, name: e.target.value })} />
        <h1>执行图 · 草稿修订 {base.revision} · {base.latest ? '发布版 v' + base.latest : '未发布'}{dirty && ' · 有未保存修改'}</h1>
      </div>
      <div className={c.commands}>
        {wide && tools.map(tool => <Button key={tool.key} disabled={tool.disabled} onClick={tool.onClick}
          aria-label={tool.label} title={tool.label} icon={'icon' in tool ? tool.icon : undefined}>{'icon' in tool ? null : tool.label}</Button>)}
        {canEdit && <Button type="primary" disabled={!name.trim() || busy || !dirty || !!conflict} onClick={() => save()}>保存草稿</Button>}
        <Button disabled={!name.trim() || busy || !!conflict} onClick={preflight}>发布预检</Button>
        {project && !!base.latest && <Button disabled={busy} onClick={() => activity(true)}>运行与记录</Button>}
        {!wide && tools.length > 0 && <Dropdown trigger={['click']} menu={{ items: tools }}>
          <Button aria-label="更多工具">更多<DownOutlined aria-hidden="true" /></Button>
        </Dropdown>}
      </div>
    </div>
    <div className={c.feedback}>
      {notice && <Alert type="success" showIcon title={notice} />}
      {error && !review && <Alert type="error" showIcon title={error} />}
      {conflict && <div className={s.note} role="alert">
        <strong>修订冲突，已保留本地输入。服务器当前修订 {conflict.revision}。</strong>
        <details><summary>核对本地差异</summary><Compare before={conflict.draft} draft={draft} /></details>
        <div className={s.actions}>
          {create && <Button disabled={busy} onClick={() => save(true)}>另存为新图</Button>}
          <Button disabled={busy} onClick={() => discard(() => {
            saved(conflict); set(initial(conflict)); stale(undefined); report([]); choose(''); frame(v => v + 1)
          }, '打开服务器修订会替换当前画布中的本地修改。', '放弃并打开服务器修订')}>放弃本地修改</Button>
        </div>
      </div>}
      {issues.length > 0 && <div className={s.note} role="alert">
        <strong>预检发现 {issues.length} 项问题</strong>
        {issues.map((issue, i) => <div key={i} className={s.row}>
          {issue.node && <Button onClick={() => choose(issue.node)}>{issue.node}</Button>}
          <span className={s.grow}>{issue.field} · {issue.reason}</span>
        </div>)}
      </div>}
    </div>
    <div className={c.editor}>
      <div className={c.plane}>
        <Canvas draft={draft} catalog={catalog} selected={selected} choose={choose} invalid={invalid} fitKey={fit}
          wire={wire} selectWire={canEdit && !busy ? selectWire : undefined}
          deleteWire={wire?.edge && canEdit && !busy ? () => applyWire(writeConnection(draft, undefined, wire.edge)) : undefined}
          update={canEdit && !busy ? node => edit(replace(draft, node.id, node)) : undefined} />
        {empty && canEdit && <div className={c.welcome} role="group" aria-label="开始编排">
          <strong>从开始节点出发</strong>
          <p>先设置入口，再连接处理步骤和结束节点。也可以试用示例。</p>
          <div className={s.actions}>
            <Button type="primary" disabled={!start || busy} onClick={() => insert(start)}>添加开始节点</Button>
            <Button disabled={busy} onClick={addFlow ?? (() => pick(0))}>{addFlow ? '添加执行流' : '预览数值加一'}</Button>
          </div>
          {!start && <p>缺少开始步骤，请检查模块是否已启用。</p>}
        </div>}
      </div>
      <section className={c.sidebar} aria-label="步骤与节点属性" ref={sidebar}>
        {wire && canEdit && !busy && <ConnectionInspector key={JSON.stringify([wire.from, wire.to, wire.edge?.when, !!wire.edge])}
          draft={draft} selection={wire} catalog={catalog} choose={choose} apply={applyWire} />}
        {canEdit && <PresetSteps draft={draft} selected={n} catalog={catalog} busy={busy} edit={(next, id) => { edit(next, true); choose(id) }} />}
        {canEdit && project && <ProjectTemplates client={client} project={project} name={name} draft={draft} selected={n} catalog={catalog}
          addFlow={!empty ? addFlow : undefined}
          target={{ projectId: project.id, id: base.id, revision: base.revision, latest: base.latest }}
          unavailable={dirty || !!conflict || !base.id}
          ruleSource={base.actions.includes('engine.rules') && !!base.latest && base.versions[0]?.revision === base.revision}
          appended={(summary, added) => {
            const updated = { ...base, ...summary, replaced: undefined, draft: {
              nodes: [...draft.nodes, ...added.nodes], edges: [...draft.edges, ...added.edges],
            } }
            saved(updated); set(initial(updated)); report([]); clear()
            choose(added.nodes[0]!.id); frame(v => v + 1); project.refreshGraphs()
            announce('已保存草稿修订 ' + summary.revision + '。新增入口已暂停，请核对后设置手动来源并发布。')
          }}
          busy={busy} create={create} saved={announce} edit={(next, id) => { edit(next, true); choose(id) }} />}
        {canEdit && <div className={c.add}>
          <Select aria-label="步骤目录" showSearch={{ optionFilterProp: 'label' }} value={step} onChange={select}
            placeholder="选择已安装步骤" options={choices.map(v => ({ value: v.type + '@' + v.version, label: v.title + ' · v' + v.version + ' · ' + v.provider }))} />
          <Button aria-label="添加步骤" icon={<PlusOutlined />} disabled={!step || busy || draft.nodes.length >= 256} onClick={() => insert()}>添加步骤</Button>
        </div>}
        <label className={s.field}>节点导航<Select aria-label="节点导航" value={n?.id} placeholder="选择节点查看属性"
          options={draft.nodes.map(v => ({ label: title(v, catalog) + ' · ' + v.id, value: v.id }))} onChange={choose} /></label>
        {n ? <Inspector key={n.id} context={context} draft={draft} node={n} catalog={catalog}
          edit={next => edit(next, next.nodes.length > draft.nodes.length)} choose={choose}
          selectEdge={edge => selectWire({ from: edge.from, to: edge.to, edge })} readOnly={!canEdit || busy} /> :
          !wire && <div className={s.note}>在画布上选择节点，或从节点导航定位，查看端口、参数和连线。
            {canEdit && !empty && '点击节点右侧出口和目标左侧入口即可连线，点选连线可修改条件或删除。'}</div>}
        {base.id && <div className={s.muted}>执行图标识 <CopyableID value={base.id} label="复制执行图标识" /></div>}
      </section>
    </div>
    {flow && canEdit && project?.renderFlowTemplate?.(draft,
      (next, id) => { edit(next, true); choose(id); showFlow(false) },
      () => { showFlow(false); pick(0) }, () => showFlow(false))}
    {candidate && fragment && <Modal open title="预览模板" width={850} okText="追加到画布" cancelText="取消" onCancel={() => pick(undefined)}
      okButtonProps={{ disabled: busy || !canEdit || draft.nodes.length + fragment.nodes.length > 256 || fragment.nodes.some(n => !specFor(n, catalog)) }}
      onOk={() => { const next = append(draft, fragment); edit(next, true); choose(next.nodes[draft.nodes.length]?.id ?? ''); pick(undefined) }}>
      <div className={s.stack}>
        <label className={s.field}>模板<Select aria-label="模板" value={template} options={templates.map((t, value) => ({ value, label: t.name }))} onChange={pick} /></label>
        {candidate.description} 追加后保留原图，新增入口默认暂停。可撤销，不会自动保存或发布。
        {fragment.nodes.some(n => !specFor(n, catalog)) && <Alert type="warning" title="模板需要的步骤版本不可用，无法追加。" />}
        <Canvas key={template} draft={fragment} catalog={catalog} />
      </div>
    </Modal>}
    {review && <EditorModal title="发布前核对" width={680} onCancel={() => { preview(undefined); clear() }}
      footer={<div className={s.actions}><Button disabled={busy} onClick={() => { preview(undefined); clear() }}>关闭预检</Button>
        <Button type="primary" disabled={!publishable || busy || layers.blocked} onClick={publish}>确认发布</Button></div>}>
      <div className={s.stack}>
        {error && <Alert showIcon type="error" title={error} />}
        <Alert type={dirty ? 'warning' : 'info'} showIcon title={dirty ? '请先保存草稿，再重新预检。' :
          base.versions[0]?.revision === base.revision ? '此修订已经发布。' : '发布不会启用自动化规则。新版本会阻止旧规则继续启动。'} />
        <strong>{review.prior?.release.name ?? '首次发布'} → {name} · 草稿修订 {base.revision}</strong>
        {project && (!!operations.length || !!dockerSteps.length) && <div className={s.note}>
          <strong>项目 · {project.name}</strong>
          <div>发布后仍需单独启动。运行时选择的服务器和服务会在手动启动时再次核对。</div>
          {operations.length > 0 && project.loading ? '正在读取构建与部署配置…' : operations.map(({ node, input, build, profile, target, transfer, product, issue }) =>
            <div className={s.row} key={node.id}>
              <div className={s.grow}>
                <strong>{node.label || node.id} · {build ? '构建' : '部署'}</strong>
                {profile && <><div>{profile.name} · 修订 {profile.revision} · {project.machineName(profile.machine)}</div>
                  {profile.script && <details><summary>核对构建脚本</summary><pre className={s.wrap}>{profile.script}</pre></details>}</>}
                {target && <div>{targetLabel(target, project)} · 修订 {target.revision}</div>}
                {input?.from && <div>运行时输入 · {input.from}.{input.port}</div>}
                {transfer} {product && ' · 产物 ' + product}
                {issue && <div className={s.problem}>{issue}</div>}
              </div>
              <Button size="small" disabled={busy} onClick={() => { preview(undefined); choose(node.id) }}>查看节点</Button>
            </div>)}
          {dockerSteps.length > 0 && project.dockerLoading ? '正在读取镜像配置…' : dockerSteps.map(({ node, title, host, issue }) =>
            <div className={s.row} key={node.id}>
              <div className={s.grow}>
                <strong>{node.label || node.id} · {title}</strong>
                {host && <div>{hostLabel(host)}</div>}
                {node.type === 'containers.compose' && <StackReview client={client} node={node} projectId={project.id} />}
                {issue && <div className={s.problem}>{issue}</div>}
              </div>
              <Button size="small" disabled={busy} onClick={() => { preview(undefined); choose(node.id) }}>查看节点</Button>
            </div>)}
        </div>}
        {publishable && <div>将发布 v{base.latest + 1}。预检时使用当前发布版的启用规则有 {review.affected.length} 条。</div>}
        {publishable && review.affected.map(r => <div key={r.id}>
          {r.spec.entry} · v{r.spec.version} · 规则修订 {r.revision} <CopyableID value={r.id} label="复制规则编号" />
        </div>)}
        {layers.rows}
        <PinnedInputs client={client} nodes={review.plan.draft.nodes} />
        <Compare before={review.prior?.plan.draft} draft={review.plan.draft} />
        <div>计划摘要 <CopyableID value={review.plan.digest} label="复制计划摘要" /></div>
      </div>
    </EditorModal>}
    {runs && <Runs context={context} base={base} close={() => { link(base.id); activity(false) }} />}
  </div>
}
