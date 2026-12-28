import { ImageProductSelect } from '../engine/ImageProductFields'
import { recordImage } from '../engine/imageProducts'
import { lazy, Suspense, useState } from 'react'
import { Alert, Button, Checkbox, Input, Radio, Select, Tag } from 'antd'
import { BranchesOutlined, CodeOutlined, DeploymentUnitOutlined, HistoryOutlined, PlayCircleOutlined, PlusOutlined } from '@ant-design/icons'
import type { BuildProfile, GraphDraft, Project, ProjectService, StepSpec } from '../../api/generated'
import { ProductChoice } from '../engine/ArtifactBuildPicker'
import { exposeProducts, withBundle, type ExtraProduct } from './artifactBundles'
import type { BuildProduct } from '../../api/generated'
import { productOptions } from '../../api/productPorts'
import { newRequestId } from '../../api/requestId'
import { LoadState, Panel } from '../../ui'
import { useNavigation } from '../../patterns/Navigation'
import { runStatus } from '../../patterns/runStatus'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useDraft } from '../../patterns/useDraft'
import EditorModal from '../../patterns/EditorModal'
import { Versions } from '../engine/GraphOverview'
import { useRestoration } from '../engine/RestoreVersion'
import { chainList, initialFilter } from './ProjectChainList'
import { projectScope } from '../projects/projectSections'
import type { Context } from '../account/Workspace'
import { channels, delay, named, title } from '../engine/model'
import DockerArguments from '../engine/DockerArgumentFields'
import { argumentProblem } from '../engine/dockerArguments'
import DockerfileRebuild from './DockerfileRebuild'
import { type DockerfileSettings, defaultDockerfile, hostLabel, hostPin, imageFromArtifact, validBuildPaths, withImage } from '../engine/dockerSteps'
import { actions as dockerActions, dockerEntry, dockerPreset, settings, type DockerAction } from '../engine/dockerPresets'
import DockerPresetDialog, { DockerPresetFields, useComposeReader } from '../engine/DockerPresetFields'
import { batches, candidates, firstRelease, preferredProduct, runtimeChoices } from './ProjectChainsBatches'
import ProjectChainsTargets from './ProjectChainsTargets'
import ProjectFanout from './ProjectFanout'
import FanoutLinks from './FanoutLinks'
import { has } from '../inventory/labels'
import { ProjectScope, pin, targetLabel } from '../engine/ProjectScope'
import type { ChainScope } from '../engine/ProjectScope'
import Runs from '../engine/Runs'
import { currentChoice, type ArtifactLaunch } from '../engine/artifactLaunch'
import { ProjectLink } from './ProjectLink'
import { ProjectChainsInputs } from './ProjectChainsInputs'
import { useChainResources } from './useChainResources'
import { serviceLaunch } from '../engine/serviceLaunch'
import ProjectChainsProfile from './ProjectChainsProfile'
import ProjectChainsVariables from './ProjectChainsVariables'
import ProjectChainsHooks from './ProjectChainsHooks'
import { ProjectChainsAttempt, verifySelections } from './ProjectChainsAttempt'
import { machines } from './machines'
import { fragment, supported, type Selection } from './templates'
import { VariableContext } from './VariableContext'
import s from '../../patterns/Fields.module.css'
import c from './ProjectChains.module.css'

const GraphEditor = lazy(() => import('../engine/GraphEditor'))
const FlowTemplateDialog = lazy(() => import('./FlowTemplateDialog'))
const ChainResourcePage = lazy(() => import('./ChainResourcePage'))
const presets = {
  SIMPLE: { title: '普通执行链', desc: '手动开始 → 等待 1 秒 → 结束', icon: <BranchesOutlined /> },
  FIRST_RELEASE: { title: '首发三入口', desc: '共用配置 · 构建并部署 / 仅构建 / 部署已有产物', icon: <BranchesOutlined /> },
  BUILD_ONLY: { title: '构建', desc: '仓库、历史目录或空目录 → Shell 构建 → 输出产物', icon: <CodeOutlined /> },
  BUILD_IMAGE: { title: '构建镜像', desc: 'Shell 构建 → 可执行文件或 Dockerfile 目录 → 镜像', icon: <CodeOutlined /> },
  HISTORY_IMAGE: { title: '已有产物构建镜像', desc: '可执行文件或 Dockerfile 目录 → 镜像', icon: <HistoryOutlined /> },
  DEPLOY_IMAGE: { title: '部署镜像', desc: '已有镜像、私库或产物 → 隔离测试容器', icon: <DeploymentUnitOutlined /> },
  COMPOSE: { title: 'Docker Compose', desc: '从清单创建可编辑的测试步骤，或按依赖发布整个服务栈', icon: <DeploymentUnitOutlined /> },
  BUILD_DISTRIBUTE: { title: '构建并部署', desc: '构建 → 传递产物 → 同机或跨机部署', icon: <DeploymentUnitOutlined /> },
  SPLIT_DEPLOY: { title: '构建一次，按产物分别分发', desc: '1 条构建链 → 2 至 6 条独立部署链', icon: <BranchesOutlined /> },
  HISTORY_DEPLOY: { title: '部署已有产物', desc: '选择历史产物 → 部署到指定服务', icon: <HistoryOutlined /> },
}
type Recipe = keyof typeof presets
type Props = Context & { project: Project; canReadArtifacts: boolean; launch?: ArtifactLaunch & { close: () => void } }
type NewProps = Props & {
  rebuild?: DockerfileSettings
  scope: ChainScope; steps: StepSpec[]; targetId: string; profileId: string; hasRepository: boolean
  services: ProjectService[]; defaultParallel: number
  saved: (id: string, preflight: boolean) => void; cancel: () => void
}

function NewChain({ rebuild, client, scope, project, account, steps, services, targetId, profileId, hasRepository, defaultParallel, saved, cancel }: NewProps) {
  const { profiles, targets, canReadArtifacts } = scope
  const { params } = useNavigation()
  const initialRecipe = params.get('recipe') === 'DEPLOY_IMAGE' ? 'DEPLOY_IMAGE' : params.get('recipe') === 'FIRST_RELEASE' ? 'FIRST_RELEASE' :
    targetId ? params.get('recipe') === 'HISTORY_DEPLOY' ? 'HISTORY_DEPLOY' : 'BUILD_DISTRIBUTE' :
    params.get('recipe') === 'BUILD_IMAGE' ? params.has('artifact') ? 'HISTORY_IMAGE' : 'BUILD_IMAGE' : profileId || params.get('recipe') === 'BUILD_ONLY' ? 'BUILD_ONLY' : 'SIMPLE'
  const initialProfile = profileId ? profiles.find(v => v.id === profileId) : profiles.length === 1 ? profiles[0] : undefined
  const initialTarget = targetId ? targets.find(v => v.id === targetId) : targets.length === 1 ? targets[0] : undefined
  const [recipe, choose] = useState<Recipe>(initialRecipe)
  const fanout = recipe === 'SPLIT_DEPLOY'
  const [name, rename] = useState<string>()
  const [buildSource, selectSource] = useState<'repository' | 'workspace' | 'empty'>(hasRepository ? 'repository' : 'empty')
  const repo = buildSource === 'repository'
  const workspace = buildSource === 'workspace' && canReadArtifacts && !fanout
  const [workspaceArtifact, setWorkspaceArtifact] = useState<string>()
  const [lock, setLock] = useState<string>()
  const [history, setHistory] = useState<string | undefined>(params.get('artifact') ?? undefined)
  const [sources, allow] = useState<string[]>([])
  const [profile, buildWith] = useState(initialProfile ? pin(initialProfile) : '')
  const [target, sendTo] = useState(initialTarget?.id ?? '')
  const [extra, add] = useState<string[]>([])
  const [batchWidth, resize] = useState<number>()
  const size = batchWidth ?? defaultParallel
  const [runtimeBuild, chooseBuild] = useState(false)
  const [runtimeDeploy, chooseTarget] = useState(false)
  const [product, output] = useState<string>()
  const [directoryRecipe, chooseDockerfile] = useState(!!rebuild)
  const [primary, define] = useState<BuildProduct>()
  const [moreProducts, addProducts] = useState<ExtraProduct[]>([])
  const [exports, expose] = useState<string[]>([])
  const [paths, setPaths] = useState(rebuild ?? defaultDockerfile)
  const [host, chooseHost] = useState<string>()
  const [after, follow] = useState<DockerAction>()
  const [registration, register] = useState<string>()
  const [options, configure] = useState(() => settings())
  const [requestId] = useState(newRequestId)
  const { run, error, busy } = useAction()
  const current = presets[recipe]
  const image = recipe === 'BUILD_IMAGE' || recipe === 'HISTORY_IMAGE'
  const dockerfile = image && directoryRecipe && steps.some(s => s.type === 'containers.dockerfile' && s.version === 1)
  const fileSettings = dockerfile ? paths : undefined
  const badPaths = dockerfile && !validBuildPaths(paths)
  const badArgs = dockerfile && !!argumentProblem(paths.buildArgs)
  const standalone = recipe === 'DEPLOY_IMAGE' || recipe === 'COMPOSE'
  const operation: DockerAction | undefined = standalone ? recipe === 'COMPOSE' ? 'compose' : 'deploy' : image ? after : undefined
  const reader = useComposeReader(operation === 'compose')
  const managed = operation === 'compose' && !!options.managed
  const choices = managed ? (scope.stackTargets ?? []).filter(h => !image || h.stage === 'test') : scope.docker
  const docker = choices.find(h => host == null ? h.targetId === params.get('docker') : hostPin(h) === host)
  const first = recipe === 'FIRST_RELEASE'
  const build = first || fanout || recipe === 'BUILD_ONLY' || recipe === 'BUILD_DISTRIBUTE' || recipe === 'BUILD_IMAGE'
  const deploy = first || recipe === 'HISTORY_DEPLOY' || recipe === 'BUILD_DISTRIBUTE'
  const profileItem = profiles.find(v => pin(v) === profile)
  const products = productOptions(profileItem?.products?.filter(p => !image || p.kind === (dockerfile ? 'directory' : 'file')))
  const destination = targets.find(t => t.id === target)
  const recommended = deploy && destination ? services.find(v => v.service === destination.service)?.products ?? [] : []
  const match = preferredProduct(products, recommended)
  const selected = preferredProduct(products, recommended, product)
  const label = name ?? [(deploy && destination?.name) || project.name, current.title].join(' · ').slice(0, 100)
  const images = steps.some(s => s.type === 'containers.build' && s.version === 1)
  const launch = steps.some(s => s.type === 'containers.deploy' && s.version === 1)
  const available = { ...supported(steps), SIMPLE: true, FIRST_RELEASE: supported(steps).BUILD_DISTRIBUTE,
    SPLIT_DEPLOY: supported(steps).BUILD_DISTRIBUTE && scope.canBuild && (scope.canDeploy || scope.canExecute),
    BUILD_IMAGE: supported(steps).BUILD_ONLY && images, HISTORY_IMAGE: images, DEPLOY_IMAGE: launch, COMPOSE: launch }
  const selection: Selection = {
    recipe: recipe === 'HISTORY_DEPLOY' ? recipe : deploy ? 'BUILD_DISTRIBUTE' : 'BUILD_ONLY',
    profile: profileItem ? pin(profileItem) : '', repository: repo, workspace,
    product: products.find(v => v.value === selected)?.value ?? '', target: destination ? pin(destination) : '',
  }
  const other = destination && deploy ? candidates(destination, targets) : []
  const ordered = destination && deploy && !runtimeDeploy ? [destination, ...extra.flatMap(id => other.filter(v => v.id === id))] : []
  const base: GraphDraft = standalone ? dockerEntry() : recipe === 'SIMPLE' ? delay() : recipe === 'HISTORY_IMAGE' ? imageFromArtifact(project.id, docker, fileSettings) :
    first ? firstRelease(selection, ordered, size) : batches(fragment(selection), ordered, size)
  const bundle = recipe === 'HISTORY_DEPLOY' && !runtimeDeploy
  const bundleTargets = destination ? targets.filter(t => t.stage === destination.stage &&
    t.machine.environment === destination.machine.environment && !ordered.some(v => v.id === t.id)) : []
  const bundleInvalid = bundle && moreProducts.length > 0 && (!primary || moreProducts.some(v =>
    !v.product || !bundleTargets.some(t => pin(t) === v.target)) || new Set(moreProducts.map(v => v.target)).size !== moreProducts.length)
  if (recipe === 'BUILD_ONLY') exposeProducts(base, profileItem?.products?.filter(p => exports.includes(p.name)) ?? [])
  const template = bundle ? withBundle(base, primary, moreProducts) : recipe === 'BUILD_IMAGE' ? withImage(base, project.id, selected, docker, fileSettings) : base
  const form = operation && { ...options, action: operation, source: image ? 'previous' as const : options.source }
  const expanded = form && dockerPreset({ draft: template, index: template.edges.length - 1, catalog: steps,
    host: docker, project: project.id, form, expose: true, reader })
  const planned = expanded?.draft ?? template
  const needsRecord = image && !!registration
  const recorded = needsRecord && docker && steps.some(s => s.type === 'containers.record' && s.version === 1)
    ? recordImage(planned, project.id, docker, registration) : undefined
  const draft = runtimeChoices(recorded ?? planned,
    runtimeBuild && build, runtimeDeploy && deploy)
  for (const n of draft.nodes) {
    if (n.type === 'engine.start') {
      n.sources = n === draft.nodes[0] ? ['MANUAL', ...sources] : ['MANUAL']
      if (!first) n.label = sources.length ? '开始' : '手动开始'
      for (const p of n.parameters ?? []) {
        if (p.kind === 'repository') p.default = lock
        if (p.kind === 'artifact' && !p.name.startsWith('artifact_')) p.default = p.name === 'workspace' ? workspaceArtifact : history
      }
    }
    if (n.type === 'engine.wait') n.inputs = [{ name: 'seconds', value: '1' }]
  }
  const dirty = !!registration || !!primary || !!moreProducts.length || !!exports.length || !!after || workspace || !!workspaceArtifact || directoryRecipe || paths !== defaultDockerfile ||
    runtimeBuild || runtimeDeploy || name != null || recipe !== initialRecipe || product != null || hasRepository !== repo ||
    profileItem !== initialProfile || destination !== initialTarget || !!lock || !!history || !!sources.length || !!host || !!extra.length
  const discard = useDraft(dirty)
  const needsBuild = build && !profileItem && !runtimeBuild
  const needsTarget = deploy && !destination && !runtimeDeploy
  const needsProduct = build && (deploy || image) && !selected
  const allowed = (!needsRecord || !!recorded) && !bundleInvalid && !badPaths && !badArgs && !!label.trim() && available[recipe] && (!expanded || !!expanded.draft) && draft.nodes.length <= 256 && !busy
  function save(preflight: boolean) {
    if (!allowed) return
    void run(async () => {
      const result = await client.call('graphSave', { id: '', projectId: project.id, name: label.trim(), draft, revision: 0, requestId })
      saved(result.id, preflight)
    })
  }
  return <Panel title="新建执行链">
    <div className={s.stack}>
      <div className={c.templates} role="group" aria-label="执行链预设">
        {(Object.keys(presets) as Recipe[]).filter(k => available[k] && (canReadArtifacts || k === 'SIMPLE' || k === 'BUILD_ONLY')).map(k =>
          <button type="button" key={k} className={c.template} disabled={busy} aria-pressed={recipe === k} onClick={() => choose(k)}>
            <strong>{presets[k].icon} {presets[k].title}</strong><span>{presets[k].desc}</span>
          </button>)}
      </div>
      <div className={s.fields}>
        <label className={s.field}>{fanout ? '构建链名称' : '执行链名称'}<Input aria-label={fanout ? '构建链名称' : '执行链名称'} maxLength={100} value={label} disabled={busy} onChange={e => rename(e.target.value)} /></label>
        {image && steps.some(s => s.type === 'containers.dockerfile' && s.version === 1) && <div className={s.field}>镜像构建方式
          <Select aria-label="镜像构建方式" value={directoryRecipe ? 'directory' : 'file'} disabled={busy}
            options={[{ value: 'file', label: '可执行文件 · 固定 scratch 配方' }, { value: 'directory', label: '目录产物 · Dockerfile' }]}
            onChange={v => { chooseDockerfile(v === 'directory'); output(undefined); setHistory(undefined) }} />
        </div>}
        {dockerfile && <>
          <label className={s.field}>上下文目录<Input aria-label="上下文目录" disabled={busy} placeholder=". 表示产物根目录" value={paths.context}
            onChange={e => setPaths({ ...paths, context: e.target.value })} /></label>
          <label className={s.field}>Dockerfile 相对路径<Input aria-label="Dockerfile 相对路径" disabled={busy} placeholder="相对上下文目录" value={paths.dockerfile}
            onChange={e => setPaths({ ...paths, dockerfile: e.target.value })} /></label>
          <DockerArguments client={client} project={project.id} value={paths.buildArgs} disabled={busy}
            change={buildArgs => setPaths({ ...paths, buildArgs })} />
        </>}
        {build && <div className={s.field}>构建配置<Select aria-label="执行链构建配置" value={profileItem ? profile : undefined}
          allowClear placeholder={fanout ? '选择多产物构建配置' : '可在画布中补充'} disabled={busy} showSearch={{ optionFilterProp: 'label' }}
          options={profiles.map(v => ({ value: pin(v), label: v.name + ' · ' + scope.machineName(v.machine) + ' · 修订 ' + v.revision }))}
          onChange={v => { buildWith(v || ''); output(undefined); expose([]) }} /></div>}
        {build && !fanout && <div className={s.field}>构建产物<Select aria-label="执行链构建产物" value={selected || undefined} disabled={!products.length || busy}
          placeholder={dockerfile ? '选择目录产物' : image ? '选择可执行文件' : deploy ? '部署时必选' : '可选'} options={products} allowClear onChange={v => output(v || '')} /></div>}
        {(image || standalone) && <div className={s.field}>Docker 服务器
          <Select aria-label="镜像构建服务器" allowClear showSearch={{ optionFilterProp: 'label' }} value={docker ? hostPin(docker) : undefined}
            loading={scope.dockerLoading} disabled={busy} placeholder={managed ? "选择项目服务" : "选择测试服务器"} onChange={v => {
              chooseHost(v || '')
              configure({ ...options, digest: '', group: undefined, source: 'local', frozen: undefined })
            }}
            options={choices.map(h => ({ value: hostPin(h), label: hostLabel(h) }))} />
        </div>}
        {image && <div className={s.field}>构建镜像后
          <Select aria-label="构建镜像后" allowClear disabled={busy} value={after} placeholder="仅输出镜像摘要"
            options={named(dockerActions)} onChange={follow} />
        </div>}
        {deploy && <div className={s.field}>部署服务<Select aria-label="执行链部署服务" value={destination?.id}
          allowClear placeholder="可在画布中补充" disabled={busy} showSearch={{ optionFilterProp: 'label' }}
          options={targets.map(v => ({ value: v.id, label: targetLabel(v, scope) }))}
          onChange={v => { sendTo(v || ''); output(undefined); add([]); resize(undefined) }} />
          {scope.addService && <div className={s.actions}>
            <Button size="small" disabled={busy} onClick={() => scope.addService?.(v => {
              sendTo(v.id); add([]); resize(undefined)
            })}>添加项目服务</Button>
            {!!extra.length && <span className={s.muted}>选用新服务将清空额外实例。</span>}
          </div>}
        </div>}
      </div>
      {image && steps.some(s => s.type === 'containers.record' && s.version === 1) &&
        <ImageProductSelect client={client} projectId={project.id} value={registration} change={register} disabled={busy} />}
      {needsRecord && <div className={s.note}>{after === 'push' ? '构建并推送成功后同时登记镜像与私库摘要。' : '构建并核对本机镜像后登记版本，可在后续执行链复用。'}</div>}
      {form && expanded && <DockerPresetFields client={client} project={scope} busy={busy} form={form} host={docker}
        version={standalone ? params.get('imageVersion') || undefined : undefined}
        result={expanded} built={image} update={next => configure({ ...next, source: image ? options.source : next.source })} />}
      {!!recommended.length && <div className={s.note}>
        <strong>服务关联产物 · {recommended.join('、')}</strong>
        {build && profileItem && <div>{match ? selected === match ? '已匹配构建输出，可另选。' : '已调整选择，请核对本次输出。' :
          '当前构建配置未提供关联产物，请检查构建输出和服务设置。'}</div>}
      </div>}
      {!fanout && (build || deploy) && <div className={s.actions}>
        {build && <Checkbox checked={runtimeBuild} onChange={e => chooseBuild(e.target.checked)} disabled={busy}>运行时选择构建配置</Checkbox>}
        {deploy && <Checkbox checked={runtimeDeploy} onChange={e => chooseTarget(e.target.checked)} disabled={busy || bundle && !!moreProducts.length}>运行时选择部署服务</Checkbox>}
        {(runtimeBuild && build || runtimeDeploy && deploy) && <span className={s.muted}>
          已选项作为默认值。手动启动时可按名称重新选择。{runtimeDeploy && deploy && '运行时选择限单实例，取消后可配置分批部署。'}
        </span>}
      </div>}
      {deploy && destination && !runtimeDeploy && <ProjectChainsTargets key={target} client={client} scope={scope} first={destination} more={extra}
        change={add} size={size} resize={resize} busy={busy}
        groups={has(account, 'nodes.read') && (has(account, 'nodes.groups') || has(account, 'nodes.approve'))} />}
      {bundle && destination && <div className={s.stack}>
        <ProductChoice client={client} projectId={project.id} label="首项项目产物" value={primary}
          disabled={busy} change={v => { define(v); setHistory(undefined) }} />
        {moreProducts.map((item, i) => {
          const set = (patch: Partial<ExtraProduct>) => addProducts(moreProducts.map((v, j) => i === j ? { ...v, ...patch } : v))
          return <div key={i} className={s.note}>
            <div className={s.fields}>
              <ProductChoice client={client} projectId={project.id} label={'项目产物 ' + (i + 2)} value={item.product}
                disabled={busy} change={product => set({ product })} />
              <div className={s.field}>部署服务 {i + 2}
                <Select aria-label={'部署服务 ' + (i + 2)} disabled={busy} showSearch={{ optionFilterProp: 'label' }}
                  placeholder="选择同环境的另一实例" value={item.target || undefined} onChange={target => set({ target })}
                  options={bundleTargets.filter(t => !moreProducts.some((v, j) => i !== j && v.target === pin(t)))
                    .map(t => ({ value: pin(t), label: targetLabel(t, scope) }))} />
              </div>
            </div>
            <Button size="small" disabled={busy} onClick={() => addProducts(moreProducts.filter((_, j) => i !== j))}>移除第 {i + 2} 项</Button>
          </div>
        })}
        <div className={s.actions}>
          <Button disabled={busy || moreProducts.length >= 31 || moreProducts.length >= bundleTargets.length}
            onClick={() => addProducts([...moreProducts, { target: '' }])}>再部署一项产物</Button>
          <span>可在运行时按同次构建填入。每项部署成功后继续下一项。</span>
        </div>
        {bundleInvalid && <Alert type="warning" title="请为每项选择项目产物和同环境内不同的部署实例。" />}
      </div>}
      {recipe === 'BUILD_ONLY' && !!profileItem?.products?.length && <div className={s.field}>供下游使用的具名产物
        <Select aria-label="供下游使用的具名产物" mode="multiple" maxCount={selected ? 30 : 31} disabled={busy}
          value={exports.filter(name => profileItem.products?.some(p => p.name === name))}
          options={profileItem.products.map(p => ({ value: p.name, label: p.name + ' · ' + p.path }))} onChange={expose} />
      </div>}
      {build && <div className={s.actions}>
        {scope.renderProfile?.(profileItem, v => { buildWith(v); output(undefined); expose([]) })}
        <span>构建工作区</span>
        <Radio.Group aria-label="构建工作区" value={fanout && !repo ? 'empty' : buildSource} disabled={busy} onChange={e => selectSource(e.target.value)}>
          <Radio value="repository">仓库提交</Radio>
          {canReadArtifacts && !fanout && <Radio value="workspace">历史工作目录</Radio>}
          <Radio value="empty">空目录</Radio>
        </Radio.Group>
        {scope.addRepository ? <Button size="small" disabled={busy} onClick={() => {
          const choose = (id?: string) => { selectSource('repository'); setLock(id) }
          scope.addRepository?.(choose, choose)
        }}>添加项目仓库</Button> : !hasRepository && <ProjectLink project={project.id} panel="repos" label="登记项目仓库" />}
      </div>}
      {[...new Map(draft.nodes.flatMap(n => n.parameters ?? []).filter(p => ['repository', 'artifact'].includes(p.kind) && !p.name.startsWith('artifact_')).map(p => [p.name, p])).values()].map(p => <div className={s.field} key={p.name}>
        默认{p.kind === 'repository' ? '仓库提交' : p.name === 'workspace' ? '工作目录' : dockerfile ? '目录产物' : '部署产物'}（可留空，运行时选择）
        {scope.renderResource(p, p.default ?? undefined, p.kind === 'repository' ? setLock : p.name === 'workspace' ? setWorkspaceArtifact : setHistory,
          busy, image && !dockerfile && p.name !== 'workspace', undefined, p.name === 'workspace' || dockerfile)}
      </div>)}
      {build && profileItem && <>
        <strong>构建服务器 · {scope.machineName(profileItem.machine)}</strong>
        {profileItem.script && <details><summary>构建脚本 · 超时 {profileItem.timeout} 秒</summary><pre className={s.wrap}>{profileItem.script}</pre></details>}
        <VariableContext client={client} machine={profileItem.machine} />
      </>}
      {deploy && destination && <VariableContext client={client} machine={destination.machine} deploy />}
      {fanout ? <ProjectFanout client={client} scope={scope} services={services} name={label} profile={profileItem} requestId={requestId}
        repository={repo} lockId={lock} defaultBatch={defaultParallel} saved={saved} busy={busy} error={error} run={run}
        groups={has(account, 'nodes.read') && (has(account, 'nodes.groups') || has(account, 'nodes.approve'))}
        cancel={() => discard(cancel)} /> : <>
      <div className={s.field}>自动化触发来源（可选）
        <Select aria-label="自动化触发来源" mode="multiple" showSearch={{ optionFilterProp: 'label' }} value={sources} onChange={allow} disabled={busy}
          options={named(channels).filter(v => v.value !== 'MANUAL')} placeholder="默认仅允许手动运行" />
        {!!sources.length && <span className={s.muted}>发布后在触发规则中配置来源并启用。手动入口保留。</span>}
      </div>
      <div className={s.note}>{first ? '三个独立入口共用构建和部署配置。自动化来源只加到「构建并部署」，另两个入口默认仅手动运行。' : ordered.length > 1
        ? (build ? '构建' : '选择历史产物') + ' → 部署 ' + ordered.length + ' 个实例 · ' + Math.ceil(ordered.length / size) + ' 批 → 结束'
        : draft.nodes.map(n => title(n, steps)).join(' → ')}
        {recipe === 'SIMPLE' && <div>无需仓库或服务器，可直接发布并手动运行。打开画布可插入更多步骤。</div>}
        {deploy && destination && <div>
          {destination.stage === 'production' && <Tag color="orange">生产环境</Tag>}
          {build && profileItem && (destination.machine.target === profileItem.machine.target ? '同机部署' : '跨机部署')}{' '}
          {scope.machineName(destination.machine)} → {destination.path}
        </div>}
        {badPaths && <Alert type="warning" title="请输入产物内的相对路径。根目录用 . 表示，不能使用上级目录或绝对路径。" />}
        {dockerfile && <div>请使用同平台的目录产物。选定服务器上的经典 Docker 引擎会执行目录内的 Dockerfile，按 .dockerignore 过滤上下文。RUN 无网络，所需依赖可在前置构建中准备。</div>}
        {image && <div>{!dockerfile && '请选择与目标平台匹配的可执行文件。'}{!after && '构建镜像后，可继续插入推送、导出或部署测试容器步骤。'}
          {!docker && '发布前请绑定支持镜像操作的测试服务器。'}</div>}
      </div>
      {(needsBuild || needsTarget || needsProduct) && <div className={s.actions}>
        <span>可以先创建草稿。发布前请补齐{[needsBuild && '构建配置', needsProduct && '构建产物', needsTarget && '部署服务'].filter(Boolean).join('、')}。</span>
        {(needsBuild || needsProduct) && !scope.renderProfile && <span>请联系有构建配置权限的项目管理员。</span>}
        {needsTarget && canReadArtifacts && !scope.addService && <ProjectLink project={project.id} panel="services" label="管理项目服务" />}
      </div>}
      {targetId && deploy && !initialTarget && !destination && <Alert type="warning" title="指定服务不在当前可用目标中，请重新选择。" />}
      {image && !available[recipe] && <Alert type="warning" title="当前未安装镜像构建步骤。" />}
      {first && !available[recipe] && <Alert type="warning" title="首次发布需要构建和部署步骤。请核对已启用的模块或选择其他预设。" />}
      {draft.nodes.length > 256 && <Alert type="warning" title="本次编排超过 256 个节点，请减少实例或拆分子流。" />}
      {image && params.has('docker') && !scope.dockerLoading && !docker && <Alert type="warning" title="指定 Docker 服务器当前不可用，请重新选择。" />}
      {profileId && build && !initialProfile && !profileItem && <Alert type="warning" title="指定构建配置已不可用，请重新选择。" />}
      {error && <Alert type="error" title={error} />}
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!allowed} onClick={() => save(false)}>创建并编辑执行链</Button>
        <Button disabled={!allowed || needsBuild || needsTarget || needsProduct || image && !docker}
          onClick={() => save(true)}>创建并预检发布</Button>
        <Button disabled={busy} onClick={() => dirty ? discard(cancel) : cancel()}>取消</Button>
      </div>
      </>}
    </div>
  </Panel>
}

export default function ProjectChains(props: Props) {
  const { project, client, account, canReadArtifacts } = props
  const { params, replaceQuery, navigate } = useNavigation()
  const read = account.scoped.includes('engine.read')
  const grants = useRead(client, 'capabilities', account.permissions.includes('engine.create'))
  const create = !!grants.data?.objects.some(o => o.module === 'projects' && o.id === project.id && o.actions.includes('projects.manage'))
  const list = useRead(client, 'graphList', read)
  const [modal, show] = useState<{ id: string; tab: string; version?: number }>()
  const [firstRelease, preflight] = useState('')
  const firstRequested = params.getAll('recipe').includes('FIRST_RELEASE')
  const buildRequested = params.getAll('recipe').includes('BUILD_ONLY')
  const invalidFirst = (firstRequested || buildRequested) && (!canReadArtifacts || params.getAll('recipe').length !== 1 ||
    params.getAll('project').length !== 1 || params.get('project') !== project.id ||
    [...params.keys()].some(k=>!['project','tab','panel','recipe'].includes(k)))
  const [creating, start] = useState(!invalidFirst && (buildRequested || params.has('profileId') ||
    (params.has('targetId') || params.get('recipe') === 'BUILD_IMAGE' || params.get('recipe') === 'DEPLOY_IMAGE' || firstRequested) && canReadArtifacts))
  const profileId = params.getAll('profileId').length === 1 ? params.get('profileId')! : ''
  const targetId = params.getAll('targetId').length === 1 ? params.get('targetId')! : ''
  const chain = !invalidFirst && params.getAll('chain').length === 1 ? params.get('chain')! : ''
  const pinned = params.get('run')
  const history = params.get('view') === 'history'
  const handoff = serviceLaunch(params, project.id)
  const serviceTarget = invalidFirst ? '' : params.get('serviceTarget') ?? ''
  const links = useQuery(client, 'graphServiceLinks', { projectId: project.id, targetId: serviceTarget },
    read && canReadArtifacts && /^[A-Z2-7]{26}$/.test(serviceTarget))
  const linked = new Map(links.data?.map(v => [v.graphId, v]))
  const id = props.launch?.choice.id ?? modal?.id ?? chain
  const query = useQuery(client, 'graphDetail', { id, version: 0 }, !!id && read)
  const flow = useRestoration(() => { query.reload(); void list.reload() })
  const record = query.data
  const all = list.data?.filter(v => v.projectId === project.id)
  const visible = serviceTarget ? links.data && all?.filter(v => linked.has(v.id)) : all
  const [filter, setFilter] = useState(initialFilter)
  const items = visible && chainList(visible, filter)
  const newForm = !id && create && creating
  const active = read && (!!id || newForm)
  const catalog = useRead(client, 'graphSteps', active)
  const runtime = useQuery(client, 'deliveryRuntime', { projectId: project.id }, active)
  const builds = useQuery(client, 'deliveryBuilds', { id: project.id }, active)
  const [profiles, update] = useState<BuildProfile[]>()
  const detail = useQuery(client, 'projectDetail', { id: project.id }, active)
  const servers = detail.data ? machines(detail.data) : []
  const targets = useQuery(client, 'deployTargets', { id: project.id }, (active || !!serviceTarget && read) && canReadArtifacts)
  const service = targets.data?.targets.find(v => v.id === serviceTarget)
  const hasDocker = active && canReadArtifacts && !!catalog.data?.some(step => step.type === 'containers.build')
  const docker = useQuery(client, 'containerList', { projectId: project.id, offset: 0, id: '' }, hasDocker)
  const editor = !!chain && !pinned && !history
  const repos = useQuery(client, 'repositories', { id: project.id }, newForm || read && editor && has(account, 'delivery.sources'))
  const resources = useChainResources(newForm || editor ? project.id + '/' + chain : '', repos.data, targets.data)
  const { repository, page, request } = resources
  const scope: ChainScope = { id: project.id, name: project.name, graphs: all ?? [], profiles: profiles ?? builds.data?.profiles ?? [],
    current: id, refreshGraphs: list.reload, catalog: catalog.data ?? [],
    docker: docker.data?.canImage ? docker.data.targets.filter(h => h.stage === 'test' && !h.disabledImages && h.projectId === project.id) : [],
    stackTargets: docker.data?.canImage && docker.data.canControl ? docker.data.targets.filter(h =>
      h.projectId === project.id && !h.targetId.startsWith('server.') && !h.disabledImages && !h.disabledControl &&
      (h.stage === 'test' && page?.canDeploy || h.stage === 'production' && page?.canExecute)) : [],
    dockerLoading: hasDocker && !docker.data && !docker.error,
    renderDockerPreset: hasDocker && catalog.data?.some(s => s.type === 'containers.deploy' && s.version === 1)
      ? (draft, selected, busy, edit, close) => <DockerPresetDialog client={client} project={scope} draft={draft}
        selected={selected} busy={busy} edit={edit} close={close} catalog={scope.catalog} /> : undefined,
    renderHook: (rule, entry, patch) => <ProjectChainsHooks client={client} projectId={project.id} rule={rule} entry={entry} patch={patch} />,
    targets: page?.targets ?? [], canReadArtifacts,
    canBuild: !!builds.data?.canBuild, canDeploy: !!page?.canDeploy, canExecute: !!page?.canExecute,
    loading: !builds.data && !builds.error || canReadArtifacts && !targets.data && !targets.error,
    renderAttempt: (attempt, run, build) => <ProjectChainsAttempt key={attempt.operation} client={client} projectId={project.id}
      id={attempt.operation} run={run} build={build} iteration={attempt.iteration} />,
    verifySelections: selections => verifySelections(client, project.id, selections),
    renderVariables: (ports, action) => <ProjectChainsVariables client={client} projectId={project.id} ports={ports} {...action} />,
    machineName: machine => servers.find(v => v.value === machine.reference && v.use.target === machine.target)?.label ?? machine.target,
    addRepository: resources.addRepository,
    renderFlowTemplate: (draft, edit, examples, close) =>
      <Suspense fallback={<LoadState state="loading" />}><FlowTemplateDialog client={client} scope={scope}
        services={page?.services ?? []} draft={draft} edit={edit} examples={examples} close={close} /></Suspense>,
    addService: resources.addService && (choose => resources.addService?.(target => { detail.reload(); choose(target) })),
    refresh: () => { update(undefined); builds.reload(); targets.reload(); detail.reload(); docker.reload(); runtime.reload() },
    renderProfile: builds.data?.canConfigure ? (profile, change) =>
      <ProjectChainsProfile client={client} project={project} defaults={runtime.data?.effective} services={page?.services ?? []} profile={profile} bind={saved => {
        update([...scope.profiles.filter(v => v.id !== saved.id), saved])
        detail.reload()
        change(pin(saved))
      }} /> : undefined,
    renderResource: (port, value, change, busy, executable, onlyRepository, directory) => (port.kind === 'repository' || port.kind === 'artifact' && canReadArtifacts) &&
      <ProjectChainsInputs key={port.kind === 'repository' ? repository?.set.revision : undefined} client={client} projectId={project.id}
        port={port} value={value} change={change} busy={busy} executable={executable} onlyRepository={onlyRepository} directory={directory}
        inline={!!resources.addRepository} /> }
  const keys = ['chain', 'targetId', 'profileId'].filter(key => params.has(key))
  const invalidImage = (params.has('imageVersion') || params.get('recipe') === 'DEPLOY_IMAGE') &&
    (!canReadArtifacts || params.get('recipe') !== 'DEPLOY_IMAGE' || params.getAll('imageVersion').length !== 1 ||
      !/^[A-Z2-7]{26}$/.test(params.get('imageVersion') ?? '') || params.getAll('project').length !== 1 ||
      params.get('project') !== project.id || [...params.keys()].some(k => !['project', 'tab', 'panel', 'recipe', 'imageVersion'].includes(k)))
  const rebuild = params.get('buildRecord') ?? ''
  const invalidRebuild = params.has('buildRecord') && (!params.has('artifact') || !params.get('docker') ||
    params.getAll('buildRecord').length !== 1 || !/^[A-Za-z0-9_.:-]{1,128}$/.test(rebuild) ||
    params.getAll('project').length !== 1 || params.get('project') !== project.id ||
    [...params.keys()].some(k => !['project', 'tab', 'panel', 'recipe', 'docker', 'artifact', 'buildRecord'].includes(k)))
  const invalid = handoff === false || !!handoff && !canReadArtifacts ||
    invalidRebuild || invalidFirst || invalidImage || params.has('attempt') && (!pinned || !params.has('version') || params.getAll('attempt').length !== 1 ||
    !/^[A-Z2-7]{26}$/.test(params.get('attempt')!)) ||
    params.has('serviceTarget') && (!canReadArtifacts || !!keys.length || params.getAll('serviceTarget').length !== 1 ||
    params.has('recipe') || !/^[A-Z2-7]{26}$/.test(serviceTarget)) ||
    history && (params.getAll('view').length !== 1 || !serviceTarget && !chain || params.has('run') || params.has('step')) ||
    params.has('run') && (!chain || params.getAll('run').length !== 1 || !/^[A-Z2-7]{26}$/.test(pinned ?? '') ||
    params.has('step') || params.has('recipe') || params.has('version') && (params.getAll('version').length !== 1 ||
    !/^[1-9]\d*$/.test(params.get('version')!) || !Number.isSafeInteger(Number(params.get('version'))))) ||
    params.getAll('recipe').length > 1 || params.getAll('docker').length > 1 ||
    params.has('artifact') && (params.get('recipe') !== 'BUILD_IMAGE' || params.getAll('artifact').length !== 1 || !/^[A-Z2-7]{26}$/.test(params.get('artifact')!)) ||
    params.has('docker') && params.get('recipe') !== 'BUILD_IMAGE' ||
    params.get('recipe') === 'BUILD_IMAGE' && (!canReadArtifacts || params.has('targetId') || params.has('chain')) ||
    keys.length > 0 && (params.getAll('project').length !== 1 || params.get('project') !== project.id ||
    params.has('chain') && keys.length > 1 || params.has('targetId') && !canReadArtifacts ||
    keys.some(key => params.getAll(key).length !== 1 || !/^[A-Z2-7]{26}$/.test(params.get(key)!)))
  const denied = (firstRequested || buildRequested) && (!account.permissions.includes('engine.create') || !!grants.data && !create)
  const error = invalid ? '执行链或部署目标链接不明确。' : denied ? '请申请执行图创建和本项目管理权限。' :
    query.error || catalog.error || list.error || links.error
  const resourceError = builds.error || targets.error || repos.error || runtime.error
  function closeHistory() {
    if (!pinned && !(history && chain)) { show(undefined); void list.reload(); return }
    const origin = projectScope(params, project.id)
    if (!origin.focusService || !canReadArtifacts) { open(''); return }
    navigate('/console/projects?' + new URLSearchParams({ ...origin, project: project.id, tab: 'delivery', panel: 'services' }), true)
  }
  function open(next: string, review = false) {
    preflight(review ? next : '')
    start(false)
    show(undefined)
    if (!next) update(undefined)
    replaceQuery(q => {
      q.set('project', project.id)
      q.delete('targetId')
      q.delete('serviceTarget')
      q.delete('serviceEntry')
      q.delete('entryTarget')
      if (history) q.delete('view')
      q.delete('profileId')
      q.delete('recipe')
      q.delete('docker')
      q.delete('buildRecord')
      q.delete('artifact')
      q.delete('imageVersion')
      q.delete('step')
      q.delete('run')
      q.delete('attempt')
      q.delete('version')
      if (next) q.set('chain', next)
      else q.delete('chain')
    })
    void list.reload()
  }
  if (props.launch) {
    const launch = props.launch
    const stale = !read || !canReadArtifacts || launch.artifact.projectId !== project.id || query.error || record && !currentChoice(launch, record)
    if (stale || !record) return <EditorModal title="使用指定产物" onCancel={launch.close} footer={<Button onClick={launch.close}>返回产物</Button>}>
      {stale ? <Alert type="warning" title="发布版本或权限已变化，请刷新入口后重新选择。" /> : <LoadState state="loading" />}
    </EditorModal>
    return <ProjectScope.Provider value={scope}><Runs context={props} base={record} launch={launch} close={launch.close} /></ProjectScope.Provider>
  }
  if (!read) return <Alert type="info" title="需要执行图查看权限才能进入项目执行链。" />
  if (error || record && record.projectId !== project.id) return <Alert type="warning" title={error || '此执行链不属于当前项目或已失去权限。'}
    action={<Button onClick={() => { query.reload(); void catalog.reload(); open('') }}>返回并刷新</Button>} />
  const form = (rebuild?: DockerfileSettings) => <NewChain {...props} scope={scope} steps={catalog.data!} rebuild={rebuild}
    defaultParallel={runtime.data?.effective.parallel ?? 1} hasRepository={!!repository?.set.items.length}
    services={page?.services ?? []} targetId={targetId || serviceTarget} profileId={profileId} saved={open} cancel={() => open('')} />
  const ready = catalog.data && (runtime.data || runtime.error) && (builds.data || builds.error) && (!canReadArtifacts || targets.data || targets.error)
  return <ProjectScope.Provider value={scope}>
    <div className={s.stack} style={request ? { display: 'none' } : undefined} inert={!!request}>
      {resourceError && <Alert type="warning" title={'部分项目配置暂不可用 · ' + resourceError} />}
      {chain && !pinned && !history ? (record && catalog.data ? <div className={c.editor}>
        <Suspense fallback={<LoadState state="loading" />}>
          <GraphEditor context={props} initialRecord={{ ...record, draft: { nodes: record.draft.nodes ?? [], edges: record.draft.edges ?? [] } }}
            catalog={catalog.data} create={create} firstRelease={firstRelease === record.id} close={() => open('')} />
        </Suspense>
      </div> : <LoadState state="loading" />) : <>
        {grants.error && <Alert type="warning" title={grants.error} action={<Button onClick={grants.reload}>重新核对权限</Button>} />}
        {serviceTarget && !newForm && <div className={s.note}>
          <div className={s.actions}>
            <strong className={s.grow}>服务关联执行链 · {service?.name || serviceTarget}</strong>
            <Button onClick={() => open('')}>全部执行链</Button>
          </div>
          <span>匹配当前草稿或最新发布版的固定目标和入口默认值。运行记录包含整条链的所有入口，实际落点请核对部署详情。</span>
        </div>}
        {!newForm && <Panel title={'项目执行链 · ' + (items?.length ?? 0)} extra={<div className={s.actions}>
          {canReadArtifacts && <ProjectLink project={project.id} panel="outputs" label="构建产物记录" />}
          {create && !newForm && <Button type="primary" icon={<PlusOutlined />} onClick={() => start(true)}>新建执行链</Button>}
          <Button onClick={() => { void list.reload(); if (serviceTarget) { links.reload(); targets.reload() } }}>刷新</Button>
        </div>}>
          {!serviceTarget && canReadArtifacts && all && <FanoutLinks client={client} projectId={project.id} graphs={all}
            open={open} rules={id => show({ id, tab: 'rules' })} revision={modal?.tab ?? ''} />}
          {!!visible?.length && <div className={s.stack}>
            <div className={s.fields}>
              <Input aria-label="查找项目执行链" placeholder="名称、执行链编号或最近运行编号" allowClear value={filter.search}
                onChange={e => setFilter({ ...filter, search: e.target.value })} />
              <Select aria-label="筛选执行链状态" value={filter.state} onChange={state => setFilter({ ...filter, state })}
                options={Object.entries({ '': '全部状态', draft: '尚未发布', unpublished: '已发布，有新草稿', published: '全部已发布',
                  running: '最近运行中', failed: '最近异常或待核对', success: '最近成功', unused: '尚未运行' }).map(([value, label]) => ({ value, label }))} />
              <Select aria-label="执行链排序" value={filter.order} onChange={order => setFilter({ ...filter, order })}
                options={[{ value: '', label: '默认排序' }, { value: 'recent', label: '最近运行优先' }, { value: 'name', label: '按名称排序' }]} />
            </div>
            {(filter.state || filter.search || filter.order) && <div className={s.actions}>
              <span>匹配 {items?.length ?? 0} / {visible.length} 条</span><Button size="small" onClick={() => setFilter(initialFilter)}>清空筛选</Button>
            </div>}
          </div>}
          {!items ? <LoadState state="loading" /> : !items.length && !!visible?.length ? <p>没有符合筛选条件的执行链。</p> : !items.length ?
            <div>{serviceTarget ? '尚无匹配此服务的可见执行链。' : create ? '新建普通执行链可直接试运行，也可以通过预设连接仓库、构建配置和部署服务。' : '暂无可见执行链。新建需要项目管理和执行图创建权限。'}</div> :
            items.map(v => <div className={s.row} key={v.id}>
              <div className={s.grow}><strong>{v.name}</strong>
                {linked.has(v.id) && <div>{linked.get(v.id)?.draft && <Tag>草稿关联</Tag>}{linked.get(v.id)?.published && <Tag>发布版关联</Tag>}</div>}
                <div><Tag color={v.latest ? 'green' : 'default'}>{v.latest ? '已发布 v' + v.latest : '未发布'}</Tag>
                  {v.revision !== v.publishedRevision && '草稿修订 ' + v.revision}</div>
                <div className={s.code}>{v.id}</div>
              </div>
              <div className={s.grow}>{v.recent ? <>最近运行 · {runStatus(v.recent.status)}
                <div className={s.muted}>{new Date(v.recent.startedAt).toLocaleString()}</div></> : '尚未运行'}</div>
              <div className={s.actions}>
                <Button type={v.latest ? 'default' : 'primary'} onClick={() => open(v.id)}>打开画布</Button>
                {!!v.latest && <>
                  <Button type="primary" icon={<PlayCircleOutlined />} onClick={() => show({ id: v.id, tab: 'runs' })}>{history ? '查看运行记录' : '运行与记录'}</Button>
                  <Button onClick={() => show({ id: v.id, tab: 'rules' })}>触发规则</Button>
                  <Button onClick={() => show({ id: v.id, tab: 'versions' })}>版本历史</Button>
                  <Button onClick={() => show({ id: v.id, tab: 'compare' })}>对比草稿</Button>
                </>}
              </div>
            </div>)}
        </Panel>}
        {newForm && (ready && catalog.data && (repos.data || repos.error) && !(rebuild && scope.dockerLoading) ?
          !rebuild ? form() : !catalog.data.some(s => s.type === 'containers.dockerfile' && s.version === 1) ?
            <Alert type="warning" title="当前安装未启用 Dockerfile 构建。" action={<Button onClick={() => open('')}>返回执行链</Button>} /> :
            <DockerfileRebuild key={params.toString()} client={client} projectId={project.id} record={rebuild} artifact={params.get('artifact')!}
              host={scope.docker.find(h => h.targetId === params.get('docker'))} cancel={() => open('')}>{form}</DockerfileRebuild> :
            <LoadState state="loading" />)}
        {modal?.tab === 'compare' && <EditorModal title="草稿与发布版本" width={850} confirmLoading={flow.busy} onCancel={() => show(undefined)}
          footer={<div className={s.actions}><Button disabled={flow.busy} onClick={() => show(undefined)}>关闭比较</Button>
            {record && <Button type="primary" disabled={flow.busy} onClick={() => open(record.id)}>打开当前草稿</Button>}</div>}>
          {record ? <Versions context={props} graph={{ ...record, draft: { nodes: record.draft.nodes ?? [], edges: record.draft.edges ?? [] } }}
            initial={0} baseline={modal.version} flow={flow} /> :
            <LoadState state="loading" />}
        </EditorModal>}
        {modal?.tab !== 'compare' && (modal || pinned || history && chain) && (record ? <Runs context={props} base={record} tab={modal?.tab ?? 'runs'}
          key={handoff ? params.toString() : record.id} service={handoff || undefined}
          compareVersion={modal && (version => show({ id: record.id, tab: 'compare', version }))} close={closeHistory} /> : <LoadState state="loading" />)}
      </>}
    </div>
    {request && <Suspense fallback={<LoadState state="loading" />}>
      <ChainResourcePage client={client} project={project} request={request} cancel={resources.cancel} />
    </Suspense>}
  </ProjectScope.Provider>
}
