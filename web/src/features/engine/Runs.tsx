import CopyableID from '../../patterns/CopyableID'
import { useContext, useEffect, useState } from 'react'
import ArtifactBuildPicker from './ArtifactBuildPicker'
import { deployInputs } from './artifactBuilds'
import { sourceInputs, sourceRequest, type ArtifactLaunch } from './artifactLaunch'
import { matchesService, type ServiceLaunch } from './serviceLaunch'
import { pin, ProjectScope, targetLabel } from './ProjectScope'
import { deliveryInput, fromEntry, projectPlan, resolvedDelivery, resourceSelections } from './projectPlan'
import { useEnvironmentReview } from './EnvironmentReview'
import { environmentReviewPlan } from './environmentPlan'
import { StackReview } from './ComposeDetails'
import { hostLabel, imagePlan } from './dockerSteps'
import ProjectRunSteps, { ProjectRunLinks } from './ProjectRunSteps'
import { retrySource } from './retry'
import { useQuery } from '../../patterns/useQuery'
import { productLabel } from '../../api/productPorts'
import EditorModal from '../../patterns/EditorModal'
import { Alert, Button, Input, Select, Tabs, Tag } from 'antd'
import type { GraphRecord, GraphRules, GraphRun, GraphValue, PublishedGraph, RunDetail } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useDraft } from '../../patterns/useDraft'
import { useAction } from '../../patterns/useAction'
import { Review } from '../../patterns/Review'
import { runStatus } from '../../patterns/runStatus'
import { acceptable, channels, requestKey } from './model'
import { downloadEvidence, matchingRuns, stepReason } from './runEvidence'
import { Parameters, PinnedInputs } from './Ports'
import Rules from './Rules'
import RelatedLogs from '../../patterns/RelatedLogs'
import s from '../../patterns/Fields.module.css'

export default function Runs({ context: { client }, base, close, tab, compareVersion, launch, service }: {
  launch?: ArtifactLaunch
  service?: ServiceLaunch
  context: Context; base: GraphRecord; close: () => void; tab?: string; compareVersion?: (version: number) => void
}) {
  const { params } = useNavigation()
  const project = useContext(ProjectScope)
  const pinned = launch ? null : params.get('run')
  const { run, busy, error, clear } = useAction()
  const [confirm, review] = useState(false)
  const [verified, verify] = useState<{ blocked: boolean; rows: React.ReactNode }>()
  const [editing, mark] = useState(false)
  const [section, open] = useState(tab ?? 'runs')
  const [changed, update] = useState(false)
  const discard = useDraft(editing || changed)
  function leave() {
    if (!busy) {
      if (editing || changed) discard(close, '关闭后将丢失未保存的规则或运行参数。', '放弃并关闭')
      else close()
    }
  }
  const [version, publish] = useState<PublishedGraph>()
  const [data, rules] = useState<GraphRules>()
  const [history, list] = useState<GraphRun[]>([])
  const [search, find] = useState('')
  const [status, filter] = useState<string>()
  const [revision, narrow] = useState<number>()
  const [query, commitQuery] = useState('')
  const [before, page] = useState<string[]>([])
  const paged = !!project && !pinned
  useEffect(() => {
    if (search === query) return
    const timer = window.setTimeout(() => { page([]); commitQuery(search) }, 200)
    return () => window.clearTimeout(timer)
  }, [query, search])
  const archive = useQuery(client, 'graphHistoryPage',
    { id: base.id, version: revision, entry: service?.entry, status, search: query, before: before.at(-1) }, paged)
  const [detail, show] = useState<RunDetail>()
  const [invalid, mismatch] = useState(false)
  const [entry, select] = useState(launch?.choice.entry ?? service?.entry ?? '')
  const [inputs, change] = useState<GraphValue[]>(() => sourceInputs(launch, []))
  const [key, reset] = useState(requestKey)
  const [cancel, stop] = useState('')
  const [closing, closeReview] = useState<RunDetail>()
  const graph = { id: base.id, version: base.latest }
  const canRun = base.actions.includes('engine.run')
  const entries = version?.plan.draft.nodes.filter(n => n.type === 'engine.start') ?? []
  const manual = entries.filter(n => n.sources?.includes('MANUAL'))
  const current = manual.find(n => n.id === entry) ?? (launch || service ? undefined : manual[0])
  const source = launch && current && version && sourceRequest(launch, version, current.id, inputs)
  const mismatchSource = !!launch && !source
  const selectedNodes = version && current ? fromEntry(version.plan.draft, current.id) : []
  const linked = service && entries.find(n => n.id === service.entry)
  const mismatchService = !!service && (service.graph !== base.id || service.version !== base.latest ||
    version?.release.version !== service.version || !linked || !project || project.id !== service.target.projectId ||
    !matchesService(service, project.targets, current ? selectedNodes : fromEntry(version.plan.draft, service.entry), linked, inputs))
  const products = current ? deployInputs(current, selectedNodes).filter(p => p.name !== launch?.choice.parameter) : []
  const plan = project && current ? projectPlan(resolvedDelivery(selectedNodes, current, inputs), project) : []
  const images = project ? imagePlan(selectedNodes, project) : []
  const layers = useEnvironmentReview(client, environmentReviewPlan(confirm ? version?.plan.draft : undefined,
    project?.id ?? base.projectId ?? '', project, current, inputs))
  const blocked = mismatchSource || mismatchService || layers.blocked || !!verified?.blocked || !!plan.length && (project?.loading || plan.some(v => v.issue)) ||
    !!images.length && (project?.dockerLoading || images.some(v => v.issue))
  const historic = useQuery(client, 'graphVersion', { id: base.id, version: detail?.run.version ?? 0 },
    !!project && !!detail && detail.run.version !== base.latest)
  const executed = (detail?.run.version === base.latest ? version : historic.data)?.plan.draft
  const active = detail?.run.status === 'running' && project && !busy ? detail.run.id : ''
  useEffect(() => {
    if (!active) return
    let live = true
    const timer = window.setTimeout(() => {
      void client.call('graphProgress', { id: active }).then(next => {
        if (!live || next.run.id !== active || next.run.graphId !== base.id || next.run.version !== detail?.run.version) return
        show(next)
        if (next.run.status !== 'running') archive.reload()
      }).catch(() => { /* The explicit refresh remains available after a failed poll. */ })
    }, 1500)
    return () => { live = false; window.clearTimeout(timer) }
  }, [active, client, base.id, detail])
  async function reload(refresh = true) {
    if (paged && refresh) archive.reload()
    const [config, runs] = await Promise.all([client.call('graphRules', graph), project ? [] : client.call('graphHistory', { ...graph, version: 0 })])
    rules(config); list(runs)
  }
  useEffect(() => {
    void run(async () => {
      if (pinned) await progress(pinned)
      publish(await client.call('graphVersion', graph))
      await reload(false)
    })
  }, [base.id, base.latest, pinned])
  async function progress(id: string) {
    show(undefined)
    const result = await client.call('graphProgress', { id })
    if (result.run.id !== id || result.run.graphId !== base.id || service && result.run.entry !== service.entry ||
      !base.versions.some(v => v.version === result.run.version) ||
      pinned && params.has('version') && result.run.version !== Number(params.get('version'))) { mismatch(true); return }
    mismatch(false)
    show(result)
  }
  function start() {
    if (!current || pinned || !confirm || blocked) return
    void run(async () => {
      const result = await client.call('graphStart', { ...graph, key, entry: current.id, inputs,
        ...(service && { service: service.target }), ...(source && { artifact: source }) })
      review(false); update(false); reset(requestKey())
      await Promise.all([reload(), progress(result.id)])
    })
  }
  const actual = base.versions.find(v => v.version === detail?.run.version)
  const match = project ? matchingRuns(archive.data?.items ?? [], search, status, revision) : history
  const older = archive.data?.items.at(-1)?.id
  function lookup() {
    const id = search.trim()
    if (!busy && /^[A-Z2-7]{26}$/.test(id)) void run(() => progress(id))
  }
  const summary = <div className={s.stack}>
    {version && mismatchSource && <Alert type="error" title="产物与所选入口或发布版本不匹配，请返回产物重新选择。" />}
    {service && version && (project?.loading ? <span>正在核对服务入口…</span> : mismatchService ?
      <Alert type="warning" title="服务、入口或发布版本已变化，请返回服务卡重新选择。" /> :
      <div className={s.note}>关联服务 {service.service} · 入口 {linked?.label || service.entry} · v{service.version}
        <div>仅显示此入口的运行记录。启动时执行整条流程，请核对涉及的所有目标。</div></div>)}
    {invalid && <Alert type="warning" title="运行与指定的执行图或版本不匹配。" />}
    {!pinned && !mismatchService && (canRun && current && version?.available ? <>
      <strong>启动发布版 v{version.release.version} · 草稿修订 {version.release.revision}</strong>
      <label className={s.field}>手动入口<Select aria-label="手动入口" disabled={!!launch || !!service || busy || confirm} options={manual.map(n => ({ value: n.id, label: n.label || n.id }))}
        value={current.id} onChange={id => { if (!busy) { select(id); change([]); update(false); reset(requestKey()) } }} /></label>
      <PinnedInputs client={client} nodes={[current]} />
      {!!current.environment?.length && <div className={s.note}>此入口将合并 {current.environment.length} 个环境变量来源，启动前可核对顺序与键名。</div>}
      {project?.renderVariables(current.parameters ?? [], { inputs, disabled: busy || confirm,
        fill: values => { change(sourceInputs(launch, values)); update(true); reset(requestKey()) } })}
      {project?.canReadArtifacts && !!products.length && <ArtifactBuildPicker key={project.id + current.id + base.latest}
        client={client} projectId={project.id} ports={products} inputs={inputs} disabled={busy || confirm}
        fill={values => { if (!busy && !confirm) { change(sourceInputs(launch, values)); update(true); reset(requestKey()) } }} />}
      <Parameters key={current.id} source="MANUAL" ports={current.parameters ?? []} inputs={inputs}
        renderResource={(p, v, update) => {
          if (!project) return null
          if (launch && p.name === launch.choice.parameter) return <div className={s.note}>
            <strong>已锁定原件 · {productLabel(launch.artifact.product)}</strong>
            <div>产物 <CopyableID value={launch.artifact.id} label="复制锁定产物编号" /></div>
            <div>SHA-256 <CopyableID value={launch.artifact.digest} label="复制锁定产物摘要" /></div>
          </div>
          const binding = p.kind === 'text' && deliveryInput(selectedNodes, current.id, p.name)
          const value = v ?? p.default ?? undefined
          if (!binding) {
            const image = selectedNodes.some(n => n.type === 'containers.build' &&
              n.inputs?.some(i => i.name === 'artifact' && i.from === current.id && i.port === p.name))
            const directory = selectedNodes.some(n => n.inputs?.some(i =>
              i.from === current.id && i.port === p.name &&
              (n.type === 'containers.dockerfile' && i.name === 'artifact' || n.type === 'delivery.shell' && i.name === 'workspace')))
            // Suggest an immutable version only for a required manual input.
            // Never change the saved graph, triggers, or a user's selection.
            const onlyRepository = p.kind === 'repository' && p.required && p.default == null ? (id: string) => {
              change(items => items.some(v => v.name === p.name) ? items : [...items, { name: p.name, value: id }])
            } : undefined
            return project.renderResource(p, value, update, busy || confirm, image, onlyRepository, directory)
          }
          const build = binding === 'profile'
          if (service && !build && p.default === service.target.targetId + '@' + service.target.revision)
            return <span>{service.service} · 已固定服务修订 {service.target.revision}</span>
          const options = build ? project.profiles.map(profile => ({ value: pin(profile),
            label: profile.name + ' · ' + project.machineName(profile.machine) + ' · 修订 ' + profile.revision })) :
            project.targets.map(t => ({ value: pin(t), label: targetLabel(t, project) + ' · 修订 ' + t.revision }))
          return <>
            <Select aria-label={build ? '本次构建配置' : '本次部署服务'} value={value} allowClear
              options={options} placeholder="按名称或服务器选择" showSearch={{ optionFilterProp: 'label' }}
              onChange={update} loading={project.loading} disabled={busy || confirm} />
            {value && !project.loading && !options.some(o => o.value === value) &&
              <span role="alert">原选择已不可见或修订已变更，请重新选择。</span>}
            <div><Button size="small" onClick={project.refresh} disabled={busy || confirm}>刷新项目资源</Button></div>
          </>
        }}
        set={v => { if (!busy && !confirm) { change(sourceInputs(launch, v)); update(!!v.length); reset(requestKey()) } }} />
      <div><Button type="primary" loading={busy && !confirm} disabled={busy || mismatchSource || !acceptable(current.parameters ?? [], inputs, 'MANUAL')} onClick={() => void run(async () => {
        if (plan.length || images.length) project?.refresh()
        verify(await project?.verifySelections(resourceSelections(selectedNodes, current, inputs)))
        review(true)
      })}>手动启动</Button></div>
    </> : version && <Alert showIcon type="info" title={version.available ? '当前没有获准的手动入口。' : '发布版所需步骤不可用，请恢复对应模块或发布修复版本。'} />)}
    {detail && <div className={s.note}>
      <strong>运行结果 · {runStatus(detail.run.status)}</strong>
      {actual && <>
        <div>实际运行 v{actual.version} · 草稿修订 {actual.revision} · {actual.name}</div>
        <div>入口 {detail.run.entry} · {detail.run.source === retrySource ? '单机补发' : channels[detail.run.source] ?? detail.run.source} · {new Date(detail.run.startedAt).toLocaleString('zh-CN')}</div>
        <div>版本摘要 <CopyableID value={actual.digest} label="复制实际版本摘要" /></div>
        <PageLink to="engine" params={{ graph: base.id, version: String(actual.version) }} label="查看对应版本" />
      </>}
      <div>运行编号 <CopyableID value={detail.run.id} label="复制运行编号" /></div>
      {project && <div className={s.actions}>
        <ProjectRunLinks project={project} current={detail.run} client={client} previous={detail.retryOf?.runId} />
        <Button size="small" onClick={() => downloadEvidence(detail)}>导出运行记录</Button>
        <span className={s.muted}>仅包含本次运行的状态、时间、摘要与操作编号，不包含参数、输出和日志。</span>
      </div>}
      <div>业务关联号 <CopyableID value={detail.run.cause} label="复制业务关联号" />
        <span className={s.muted}> 在空间审计中查找同一业务过程的操作。</span>
      </div>
      <RelatedLogs kind="run" id={detail.run.id} label="查看运行日志" />
      {detail.run.parent && <div>{detail.retryOf ? '原批次' : '上级运行'} <CopyableID value={detail.run.parent} label="复制上级运行编号" /></div>}
      {detail.retryOf && <div className={s.muted}>本次只补发一台服务器。原批次的其他机器与后续步骤保持原状。</div>}
      {project && detail.attempts.some(a => a.retryCandidate || a.retryRunId) ? <Alert type="info" showIcon
        title="从失败的部署节点核对单机补发"
        description="补发只使用原产物。若要换机或更换产物，请重新配置部署。已跳过的批次需另行安排。" /> :
        project && ['failed', 'partial', 'review', 'timeout'].includes(detail.run.status) && <Alert type="warning" showIcon
        title="先核对执行尝试和外部操作结果。重新启动会从入口执行，已完成的步骤也可能再次运行。"
        description="定位到草稿后请核对版本，修复后重新保存并发布。草稿可能已与本次运行不同。" />}
      {project && historic.error && <Alert type="warning" title="实际图版本暂不可见，以下仅显示运行记录。" action={<Button onClick={historic.reload}>重试</Button>} />}
      {project ? <ProjectRunSteps key={detail.run.id} client={client} project={project} detail={detail} base={base} draft={executed}
        started={(op, next) => {
          show(d => d?.run.id === detail.run.id ? { ...d, attempts: d.attempts.map(a => a.operation === op ?
            { ...a, retryRunId: next.id, retryCandidate: false } : a) } : d)
          if (paged) archive.reload()
        }} /> : detail.steps.map(v => {
        const step = executed?.nodes.find(n => n.id === v.node)
        return <div key={v.node} className={s.row}>
          <strong>{step?.label || v.node}</strong><span>{runStatus(v.status)} {v.reason && stepReason(v.reason, v.iteration)}</span>
          {v.dueAt > 0 && <span>{new Date(v.dueAt).toLocaleString()}</span>}
          {v.outputs?.map(o => <span className={s.code} key={o.name}>{o.name} = {JSON.stringify(o.value)}</span>)}
        </div>
      })}
      {detail.run.status === 'review' && <Alert type="warning" showIcon
        title={detail.attempts.some(v => v.status === 'review' && !v.checked) ? '仍有待核对的外部结果' : '外部结果已核对，等待原发起人收尾'}
        description="请展开执行尝试，按操作编号核对目标记录与回执。由本机操作员离线登记已证实的结果，刷新运行后再检查。仍有活动任务或未核对项时不能收尾。" />}
      <details><summary>执行尝试 · {detail.attempts.length}</summary>
        {detail.attempts.map(v => <div key={v.operation + v.generation} className={s.code}>{v.node} · 第 {v.iteration} 次 · 第 {v.generation} 代 · {runStatus(v.status)} ·{' '}
          {v.checked && <Tag color="green">已独立核对</Tag>}
          {v.finishedAt > 0 && v.startedAt > 0 && v.finishedAt >= v.startedAt && <span>{((v.finishedAt - v.startedAt) / 1000).toFixed(2)} 秒 · </span>}
          <CopyableID value={v.operation} label="复制操作编号" /></div>)}
      </details>
      {canRun && detail.run.status === 'running' && <Button danger onClick={() => stop(detail.run.id)}>取消运行</Button>}
      {canRun && detail.canAbandon && <Button danger disabled={busy} onClick={() => closeReview(detail)}>关闭已核对的运行</Button>}
    </div>}
    <div className={s.actions}><strong className={s.grow}>{pinned && project ? '查看单次运行' : '运行历史 · ' + match.length}</strong>
      <Button disabled={busy} onClick={() => void run(async () => { await reload(); if (detail) await progress(detail.run.id) })}>刷新运行</Button></div>
    {project && !pinned && <>
      <div className={s.fields}>
        <Select aria-label="筛选运行状态" placeholder="全部状态" value={status} onChange={v => { page([]); filter(v) }} allowClear
          options={['running', 'success', 'failed', 'partial', 'review', 'cancelled', 'timeout'].map(value => ({ value, label: runStatus(value) }))} />
        <Select aria-label="筛选运行版本" placeholder="全部版本" value={revision} onChange={v => { page([]); narrow(v) }} allowClear
          options={base.versions.map(v => ({ value: v.version, label: 'v' + v.version }))} />
      </div>
      <div className={s.actions}>
        <Input aria-label="搜索运行记录" className={s.grow} value={search} allowClear maxLength={128} onChange={e => find(e.target.value)}
          onPressEnter={lookup} placeholder="入口、运行编号或业务关联号" />
        <Button disabled={busy || !/^[A-Z2-7]{26}$/.test(search.trim())} onClick={lookup}>按运行编号直查</Button>
      </div>
      {archive.error ? <Alert type="error" title={archive.error} action={<Button onClick={() => { page([]); archive.reload() }}>返回最新</Button>} /> :
        !archive.data || search !== query ? '正在查询历史运行…' :
        <div className={s.muted}>第 {before.length + 1} 页 · 本页匹配 {match.length} 条。输入完整编号可直接定位运行。</div>}
    </>}
    {match.map(v => <div className={s.row} key={v.id}>
      <div className={s.grow}>
        <Tag color={v.status === 'success' ? 'green' : 'default'}>{runStatus(v.status)}</Tag>
        v{v.version} · {v.entry} · {v.source === retrySource ? '单机补发' : channels[v.source]} · {new Date(v.startedAt).toLocaleString()}
        <div><CopyableID value={v.id} label="复制运行编号" /></div>
      </div>
      {tab && !project ? <PageLink to="engine" params={{ graph: base.id, run: v.id }} label="运行详情" /> :
        <Button disabled={busy} onClick={() => void run(() => progress(v.id))}>运行详情</Button>}
    </div>)}
    {paged && (!!before.length || archive.data?.more) && <div className={s.actions}>
      <Button disabled={busy || !before.length} onClick={() => page(before.slice(0, -1))}>较新一页</Button>
      <Button disabled={busy || !archive.data?.more || !older || search !== query}
        onClick={() => { if (older) page([...before, older]) }}>更早一页</Button>
      <Button disabled={busy || !before.length} onClick={() => page([])}>返回最新</Button>
    </div>}
  </div>
  return <EditorModal title={pinned ? actual ? actual.name + ' · 运行版本 v' + actual.version : '运行详情' :
    base.name + ' · 发布版 v' + base.latest} width={760} onCancel={leave}
    footer={<Button disabled={busy} onClick={leave}>关闭面板</Button>}>
    {error && <Alert type="error" title={error} showIcon />}
    <Tabs activeKey={section} onChange={open} items={[
      { key: 'runs', label: '运行记录', children: summary },
      { key: 'rules', label: '触发规则', children: data && <Rules client={client} base={base} entries={entries} data={data} reload={reload} editing={mark}
        manual={current && canRun ? () => open('runs') : undefined} /> },
      { key: 'versions', label: '发布历史', children: base.versions.map(v => <div className={s.row} key={v.version}>
        <div className={s.grow}><strong>v{v.version} · {v.name}</strong> · 草稿修订 {v.revision} · {new Date(v.publishedAt).toLocaleString()}
          <div>版本摘要 <CopyableID value={v.digest} label="复制版本摘要" /></div>
        </div>
        {compareVersion && !pinned && <Button disabled={busy || editing || changed} onClick={() => compareVersion(v.version)}>
          {base.canRestore ? '比较与恢复' : '比较版本'} v{v.version}
        </Button>}
      </div>) },
    ]} />
    {current && version && <Review open={confirm} title="核对手动运行" action="确认启动" disabled={busy || blocked}
      close={() => { if (!busy) { review(false); clear() } }} confirm={start} error={error}
      danger="确认后立即运行，可能触发设备动作或外部服务。已发生的操作无法自动撤回。">
      <strong>{version.release.name} · v{version.release.version} · 草稿修订 {version.release.revision}</strong>
      {source && launch && <div className={s.note}>
        <strong>已核验原件 · {productLabel(launch.artifact.product)} → {current.id}.{source.parameter}</strong>
        <div className={s.code}>SHA-256 {source.digest}</div>
        {launch.artifact.pins?.map(pin => <div key={pin.alias} className={s.code}>{pin.alias} · {pin.ref} · {pin.commit}</div>)}
      </div>}
      <div>{project && '项目 ' + project.name + ' · '}入口 {current.id} · 手动 · {selectedNodes.length} 个流程节点</div>
      {service && <Alert type="info" title={'从服务 ' + service.service + ' 进入，执行以下全部流程步骤。'} />}
      {project && (project.loading && plan.length ? '正在核对项目配置…' :
        plan.map(({ node, build, input, profile, target, issue, product, transfer }) =>
          <div key={node.id} className={s.note}>
            <strong>{node.label || node.id} · {build ? '构建配置' : '部署服务'}</strong>
            {profile && <>
              <div>{profile.name} · 修订 {profile.revision} · {project.machineName(profile.machine)} · {profile.timeout} 秒</div>
              {profile.script ? <pre className={s.wrap}>{profile.script}</pre> : <span>当前账号不可见脚本内容。</span>}
              {profile.products?.map(p => <div key={p.name}>产物 · {productLabel(p)}</div>)}
            </>}
            {target && <>
              <div>{targetLabel(target, project)} · 修订 {target.revision}</div>
              {target.stage === 'production' && <Tag color="orange">将执行生产部署</Tag>}
              {transfer} {product && ' · 产物 ' + product}
            </>}
            {input?.from && <div>来自 {input.from}.{input.port}</div>}
            {issue && <Alert type="error" title={issue} />}
          </div>))}
      {project && (project.dockerLoading && images.length ? '正在核对 Docker 服务器…' :
        images.map(({ node, host, title, issue }) => <div key={node.id} className={s.note}>
          <strong>{title} · {node.label || node.id}</strong>
          <div>{host ? hostLabel(host) : '运行时指定服务器'}</div>
          {node.type === 'containers.compose' && <StackReview client={client} node={node} projectId={project.id} />}
          {node.inputs?.filter(i => !['project', 'target', 'platform'].includes(i.name)).map(i =>
            <div key={i.name} className={s.code}>{i.name} · {i.from ? i.from + '.' + i.port : i.value}</div>)}
          {issue && <Alert type="error" title={issue} />}
        </div>))}
      {(current.parameters ?? []).map(port => {
        const given = inputs.find(i => i.name === port.name)
        return <div key={port.name} className={s.code}>{port.label || port.name} · {given ? JSON.stringify(given.value) :
          port.setting ? '固定配置 v' + port.setting.version : port.default != null ? '默认 ' + JSON.stringify(port.default) : '未填写'}
        </div>
      })}
      {layers.rows}
      {verified?.rows}
      {!current.parameters?.length && <span>此入口无参数</span>}
      <PinnedInputs client={client} nodes={[current]} />
    </Review>}
    <Review open={!!cancel} title="取消运行" action="确认取消" close={() => stop('')} danger="已发生的外部操作不会自动撤回。" disabled={busy}
      confirm={() => void run(async () => { await client.call('graphCancel', { id: cancel }); await progress(cancel); stop(''); await reload() })}>
      <CopyableID value={cancel} label="复制运行编号" />
    </Review>
    {closing && <Review open title="关闭已核对的运行" action="确认关闭运行" error={error} close={() => closeReview(undefined)}
      danger="仅将这次运行标为已取消，保留原步骤状态和核对证据。不会回滚外部操作、解除其他模块的锁或执行后续步骤。"
      disabled={busy || detail?.run.id !== closing.run.id || !detail.canAbandon}
      confirm={() => void run(async () => {
        await client.call('graphAbandon', { id: closing.run.id })
        closeReview(undefined)
        await progress(closing.run.id)
        await reload()
      })}>
      <strong>{base.name} · v{closing.run.version} · {closing.run.entry}</strong>
      <div>运行编号 <CopyableID value={closing.run.id} label="复制待关闭运行编号" /></div>
      {closing.attempts.filter(v => v.checked).map(v => <div key={v.operation + v.generation} className={s.code}>
        {v.node} · 第 {v.iteration} 次 · 已独立核对 <CopyableID value={v.operation} label="复制已核对操作编号" />
      </div>)}
    </Review>}
  </EditorModal>
}
