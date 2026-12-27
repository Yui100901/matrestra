import { useEffect, useRef, useState } from 'react'
import { newRequestId } from '../../api/requestId'
import { Alert, Button, Dropdown, Grid, Input, Modal, Select } from 'antd'
import { ArrowLeftOutlined, DownOutlined, PlusOutlined, RedoOutlined, UndoOutlined } from '@ant-design/icons'
import type { GraphDraft, GraphIssue, GraphPlan, GraphRecord, GraphSummary, PublishedGraph, StepSpec } from '../../api/generated'
import { Failure, reason } from '../../api/client'
import { PageHeader, Panel, LoadState } from '../../ui'
import { useRead } from '../../patterns/useRead'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import { useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import type { Context } from '../account/Workspace'
import EditorModal from '../../patterns/EditorModal'
import Canvas from './Canvas'
import Compare from './Compare'
import Inspector from './Inspector'
import { PinnedInputs } from './Ports'
import Runs from './Runs'
import { append, arrange, blank, freeId, initial, nodeOf, replace, specFor, templates, title, transition } from './model'
import s from '../../patterns/Fields.module.css'
import c from './Editor.module.css'

function link(id: string) {
  const url = new URL(location.href)
  url.searchParams.delete('run')
  url.searchParams.delete('rule')
  if (id) url.searchParams.set('graph', id)
  else url.searchParams.delete('graph')
  history.replaceState(history.state, '', url)
}
function normalized(record: GraphRecord) {
  return { ...record, draft: { nodes: record.draft.nodes ?? [], edges: record.draft.edges ?? [] } }
}

export default function Graphs(context: Context) {
  const { client, account } = context
  const canRead = account.scoped.includes('engine.read')
  const create = account.permissions.includes('engine.create')
  const list = useRead(client, 'graphList', canRead)
  const catalog = useRead(client, 'graphSteps')
  const { run, busy, error, clear } = useAction()
  const [record, view] = useState<GraphRecord>()
  const [filter, search] = useState('')
  const [deepError, fail] = useState('')
  const [loading, wait] = useState(!!new URLSearchParams(location.search).get('graph'))
  useEffect(() => {
    const id = new URLSearchParams(location.search).get('graph')
    if (!id) return
    let live = true
    void client.call('graphDetail', { id, version: 0 }).then(r => { if (live) view(normalized(r)) })
      .catch(e => { if (live) fail(reason(e)) }).finally(() => { if (live) wait(false) })
    return () => { live = false }
  }, [client])
  function open(r?: GraphRecord) { clear(); fail(''); view(r); link(r?.id ?? '') }
  const items = list.data?.filter(g => (g.name + ' ' + g.id).toLowerCase().includes(filter.trim().toLowerCase()))
  if (record && catalog.data) return <Editor context={context} initialRecord={record} catalog={catalog.data} create={create}
    close={() => { open(); void list.reload() }} />
  return <div className={s.stack}>
    <PageHeader title="执行图" description="编排步骤，核对入口和版本，查看每次运行的结果。"
      actions={create && <Button type="primary" disabled={busy || loading} onClick={() => open(blank())}>新建执行图</Button>} />
    {(error || deepError || list.error || catalog.error) && <Alert showIcon type="error" title={error || deepError || list.error || catalog.error} />}
    {loading ? <LoadState state="loading" /> : canRead && <Panel title="图目录" extra={<Button onClick={() => { open(); void list.reload(); void catalog.reload() }}>刷新</Button>}>
      <Input allowClear aria-label="搜索执行图" placeholder="名称或标识" value={filter} onChange={e => search(e.target.value)} />
      {!items ? !list.error && <LoadState state="loading" /> : !items.length ? <LoadState state="empty" /> :
        items.map(v => <div className={s.row} key={v.id}>
          <div className={s.grow}><strong>{v.name}</strong> · 修订 {v.revision} · {v.latest ? '已发布 v' + v.latest : '未发布'}<div><CopyableID value={v.id} label="复制执行图标识" /></div></div>
          <Button disabled={busy} onClick={() => void run(async () => open(normalized(await client.call('graphDetail', { id: v.id, version: 0 }))))}>打开执行图</Button>
        </div>)}
    </Panel>}
  </div>
}

type Review = { plan: GraphPlan; prior?: PublishedGraph }
type Props = { context: Context; initialRecord: GraphRecord; catalog: StepSpec[]; create: boolean; close: () => void }

function Editor({ context, initialRecord, catalog, create, close }: Props) {
  const { hasReturn, localReturn, params } = useNavigation()
  const wide = Grid.useBreakpoint().xl
  const directory = !hasReturn || !params.has('graph')
  useEffect(() => {
    localReturn(directory)
    return () => localReturn(false)
  }, [directory, localReturn])
  const { client, account } = context
  const [requestId, renew] = useState(newRequestId)
  const [base, saved] = useState(initialRecord)
  const [h, set] = useState(() => initial(initialRecord))
  const [selected, choose] = useState('')
  const sidebar = useRef<HTMLElement>(null)
  useEffect(() => { sidebar.current?.scrollTo(0, 0) }, [selected])
  const [step, select] = useState<string>()
  const [fit, frame] = useState(0)
  const [template, pick] = useState<number>()
  const [issues, report] = useState<GraphIssue[]>([])
  const [conflict, stale] = useState<GraphRecord>()
  const [review, preview] = useState<Review>()
  const [runs, activity] = useState(() => {
    const params = new URLSearchParams(location.search)
    return !!base.latest && !!(params.get('run') || params.get('rule'))
  })
  const [notice, announce] = useState('')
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
  function change(value: Parameters<typeof transition>[1]) {
    if (busy || !canEdit) return
    set(v => transition(v, value)); report([]); announce(''); clear()
  }
  function edit(next: GraphDraft, resize = false) {
    change({ name, draft: next })
    if (resize) frame(v => v + 1)
  }
  function leave() {
    if (dirty) discard(close, '返回目录将丢失当前执行图的未保存修改。', '放弃并返回')
    else close()
  }
  async function load(id: string) {
    return normalized(await client.call('graphDetail', { id, version: 0 }))
  }
  async function record(summary: GraphSummary) {
    link(summary.id)
    const r = account.scoped.includes('engine.read') ? await load(summary.id) : { ...blank(), ...summary, draft, actions: [] }
    saved(r); set(initial(r)); stale(undefined); report([])
    announce('草稿已保存 · 修订 ' + r.revision)
  }
  function command(work: () => Promise<void>) {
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
      const create = copy || !base.id
      const summary = await client.call('graphSave', create
        ? { id: '', revision: 0, name, draft, requestId }
        : { id: base.id, revision: base.revision, name, draft })
      await record(summary)
      if (create) renew(newRequestId())
    })
  }
  function preflight() {
    command(async () => {
      const checked = await client.call('graphPreview', { id: base.id, revision: base.revision, name, draft })
      report(checked.issues)
      if (!checked.plan) { choose(checked.issues[0]?.node ?? ''); return }
      const prior = base.latest ? await client.call('graphVersion', { id: base.id, version: base.latest }) : undefined
      preview({ plan: checked.plan, prior })
    })
  }
  function publish() {
    if (!review || !publishable) return
    command(async () => {
      const result = await client.call('graphPublish', { id: base.id, revision: base.revision, digest: review.plan.digest })
      preview(undefined)
      const fresh = await load(base.id)
      saved(fresh); set(initial(fresh))
      announce('已发布 v' + result.version + '，自动化规则需单独启用。')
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
      { key: 'template', label: '追加模板', disabled: busy, onClick: () => pick(0) },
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
    ...base.latest ? [{ key: 'runs', label: '运行与规则', disabled: busy, onClick: () => activity(true) }] : [],
  ]
  return <div className={c.frame} data-workspace="canvas" onKeyDown={event => {
    if (!canEdit || !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'z') return
    if ((event.target as Element).closest('input, textarea, [contenteditable], [role=dialog]')) return
    event.preventDefault()
    change(event.shiftKey ? 'redo' : 'undo')
  }}>
    <div className={c.toolbar}>
      {directory && <Button aria-label="返回目录" title="返回目录" icon={<ArrowLeftOutlined aria-hidden="true" />} disabled={busy} onClick={leave} />}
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
          update={canEdit && !busy ? node => edit(replace(draft, node.id, node)) : undefined} />
        {empty && canEdit && <div className={c.welcome} role="group" aria-label="开始编排">
          <strong>从开始节点出发</strong>
          <p>先设置入口，再连接处理步骤和结束节点。也可以试用示例。</p>
          <div className={s.actions}>
            <Button type="primary" disabled={!start || busy} onClick={() => insert(start)}>添加开始节点</Button>
            <Button disabled={busy} onClick={() => pick(0)}>预览数值加一</Button>
          </div>
          {!start && <p>缺少开始步骤，请检查模块是否已启用。</p>}
        </div>}
      </div>
      <section className={c.sidebar} aria-label="步骤与节点属性" ref={sidebar}>
        {canEdit && <div className={c.add}>
          <Select aria-label="步骤目录" showSearch={{ optionFilterProp: 'label' }} value={step} onChange={select}
            placeholder="选择已安装步骤" options={choices.map(v => ({ value: v.type + '@' + v.version, label: v.title + ' · v' + v.version + ' · ' + v.provider }))} />
          <Button aria-label="添加步骤" icon={<PlusOutlined />} disabled={!step || busy || draft.nodes.length >= 256} onClick={() => insert()}>添加步骤</Button>
        </div>}
        <label className={s.field}>节点导航<Select aria-label="节点导航" value={n?.id} placeholder="选择节点查看属性"
          options={draft.nodes.map(v => ({ label: title(v, catalog) + ' · ' + v.id, value: v.id }))} onChange={choose} /></label>
        {n ? <Inspector key={n.id} context={context} draft={draft} node={n} catalog={catalog} edit={edit} choose={choose} readOnly={!canEdit || busy} /> :
          <div className={s.note}>在画布上选择节点，或从节点导航定位，查看端口、参数和连线。</div>}
        {base.id && <div className={s.muted}>执行图标识 <CopyableID value={base.id} label="复制执行图标识" /></div>}
      </section>
    </div>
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
        <Button type="primary" disabled={!publishable || busy} onClick={publish}>确认发布</Button></div>}>
      <div className={s.stack}>
        {error && <Alert showIcon type="error" title={error} />}
        <Alert type={dirty ? 'warning' : 'info'} showIcon title={dirty ? '请先保存草稿，再重新预检。' :
          base.versions[0]?.revision === base.revision ? '此修订已经发布。' : '发布不会启用自动化规则。新版本会阻止旧规则继续启动。'} />
        <strong>{review.prior?.release.name ?? '首次发布'} → {name} · 草稿修订 {base.revision}</strong>
        <PinnedInputs client={client} nodes={review.plan.draft.nodes} />
        <Compare before={review.prior?.plan.draft} draft={review.plan.draft} />
        <div>计划摘要 <CopyableID value={review.plan.digest} label="复制计划摘要" /></div>
      </div>
    </EditorModal>}
    {runs && <Runs context={context} base={base} close={() => { link(base.id); activity(false) }} />}
  </div>
}
