import { lazy, Suspense, useState } from 'react'
import { Alert, Button, Checkbox, Input, Select, Tag } from 'antd'
import { BranchesOutlined, CodeOutlined, DeploymentUnitOutlined, HistoryOutlined, PlayCircleOutlined, PlusOutlined } from '@ant-design/icons'
import type { BuildProfile, GraphDraft, Project, StepSpec } from '../../api/generated'
import { productOptions } from '../../api/productPorts'
import { newRequestId } from '../../api/requestId'
import { LoadState, Panel } from '../../ui'
import { useNavigation } from '../../patterns/Navigation'
import { runStatus } from '../../patterns/runStatus'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useDraft } from '../../patterns/useDraft'
import type { Context } from '../account/Workspace'
import { channels, delay, named, title } from '../engine/model'
import { ProjectScope, pin, targetLabel } from '../engine/ProjectScope'
import type { ChainScope } from '../engine/ProjectScope'
import Runs from '../engine/Runs'
import { ProjectLink } from './ProjectLink'
import { ProjectChainsInputs } from './ProjectChainsInputs'
import ProjectChainsProfile from './ProjectChainsProfile'
import ProjectChainsVariables from './ProjectChainsVariables'
import { ProjectChainsAttempt, ProjectChainsSelection } from './ProjectChainsAttempt'
import { machines } from './machines'
import { fragment, supported } from './templates'
import { VariableContext } from './VariableContext'
import s from '../../patterns/Fields.module.css'
import c from './ProjectChains.module.css'

const GraphEditor = lazy(() => import('../engine/GraphEditor'))
const presets = {
  SIMPLE: { title: '普通执行链', desc: '手动开始 → 等待 1 秒 → 结束', icon: <BranchesOutlined /> },
  BUILD_ONLY: { title: '构建', desc: '可选仓库 → Shell 构建 → 输出产物', icon: <CodeOutlined /> },
  BUILD_DISTRIBUTE: { title: '构建并部署', desc: '构建 → 传递产物 → 同机或跨机部署', icon: <DeploymentUnitOutlined /> },
  HISTORY_DEPLOY: { title: '部署已有产物', desc: '选择历史产物 → 部署到指定服务', icon: <HistoryOutlined /> },
}
type Recipe = keyof typeof presets
type Props = Context & { project: Project; canReadArtifacts: boolean }
type NewProps = Props & {
  scope: ChainScope; steps: StepSpec[]; targetId: string; profileId: string; hasRepository: boolean
  saved: (id: string) => void; cancel: () => void
}

function NewChain({ client, scope, project, steps, targetId, profileId, hasRepository, saved, cancel }: NewProps) {
  const { profiles, targets, canReadArtifacts } = scope
  const { params } = useNavigation()
  const initialRecipe = targetId ? params.get('recipe') === 'HISTORY_DEPLOY' ? 'HISTORY_DEPLOY' : 'BUILD_DISTRIBUTE' : profileId ? 'BUILD_ONLY' : 'SIMPLE'
  const initialProfile = profileId ? profiles.find(v => v.id === profileId) : profiles.length === 1 ? profiles[0] : undefined
  const initialTarget = targetId ? targets.find(v => v.id === targetId) : targets.length === 1 ? targets[0] : undefined
  const [recipe, choose] = useState<Recipe>(initialRecipe)
  const [name, rename] = useState<string>()
  const [repo, checkout] = useState(hasRepository)
  const [lock, setLock] = useState<string>()
  const [history, setHistory] = useState<string>()
  const [sources, allow] = useState<string[]>([])
  const [profile, buildWith] = useState(initialProfile ? pin(initialProfile) : '')
  const [target, sendTo] = useState(initialTarget?.id ?? '')
  const [product, output] = useState<string>()
  const [requestId] = useState(newRequestId)
  const { run, error, busy } = useAction()
  const current = presets[recipe]
  const build = recipe === 'BUILD_ONLY' || recipe === 'BUILD_DISTRIBUTE'
  const deploy = recipe === 'HISTORY_DEPLOY' || recipe === 'BUILD_DISTRIBUTE'
  const profileItem = profiles.find(v => pin(v) === profile)
  const products = productOptions(profileItem?.products)
  const selected = product ?? (products.length === 1 ? products[0]!.value : '')
  const destination = targets.find(t => t.id === target)
  const label = name ?? [(deploy && destination?.name) || project.name, current.title].join(' · ').slice(0, 100)
  const available = { ...supported(steps), SIMPLE: true }
  const draft: GraphDraft = recipe === 'SIMPLE' ? delay() : fragment({
    recipe, profile: profileItem ? pin(profileItem) : '', repository: repo,
    product: products.find(v => v.value === selected)?.value ?? '', target: destination ? pin(destination) : '',
  })
  for (const n of draft.nodes) {
    if (n.type === 'engine.start') {
      n.sources = ['MANUAL', ...sources]
      n.label = sources.length ? '开始' : '手动开始'
      for (const p of n.parameters ?? []) p.default = p.kind === 'repository' ? lock : history
    }
    if (n.type === 'engine.wait') n.inputs = [{ name: 'seconds', value: '1' }]
  }
  const dirty = name != null || recipe !== initialRecipe || product != null || hasRepository !== repo ||
    profileItem !== initialProfile || destination !== initialTarget || !!lock || !!history || !!sources.length
  const discard = useDraft(dirty)
  const needsBuild = build && !profileItem
  const needsTarget = deploy && !destination
  const needsProduct = build && deploy && !selected
  return <Panel title="新建执行链">
    <div className={s.stack}>
      <div className={c.templates} role="group" aria-label="执行链预设">
        {(Object.keys(presets) as Recipe[]).filter(k => available[k] && (canReadArtifacts || k === 'SIMPLE' || k === 'BUILD_ONLY')).map(k =>
          <button type="button" key={k} className={c.template} disabled={busy} aria-pressed={recipe === k} onClick={() => choose(k)}>
            <strong>{presets[k].icon} {presets[k].title}</strong><span>{presets[k].desc}</span>
          </button>)}
      </div>
      <div className={s.fields}>
        <label className={s.field}>执行链名称<Input aria-label="执行链名称" maxLength={100} value={label} disabled={busy} onChange={e => rename(e.target.value)} /></label>
        {build && <div className={s.field}>构建配置<Select aria-label="执行链构建配置" value={profileItem ? profile : undefined}
          allowClear placeholder="可在画布中补充" disabled={busy} showSearch={{ optionFilterProp: 'label' }}
          options={profiles.map(v => ({ value: pin(v), label: v.name + ' · ' + scope.machineName(v.machine) + ' · 修订 ' + v.revision }))}
          onChange={v => { buildWith(v || ''); output(undefined) }} /></div>}
        {build && <div className={s.field}>构建产物<Select aria-label="执行链构建产物" value={selected || undefined} disabled={!products.length || busy}
          placeholder={deploy ? '部署时必选' : '可选'} options={products} allowClear onChange={v => output(v || '')} /></div>}
        {deploy && <div className={s.field}>部署服务<Select aria-label="执行链部署服务" value={destination?.id}
          allowClear placeholder="可在画布中补充" disabled={busy} showSearch={{ optionFilterProp: 'label' }}
          options={targets.map(v => ({ value: v.id, label: targetLabel(v, scope) }))} onChange={v => sendTo(v || '')} /></div>}
      </div>
      {build && <div className={s.actions}>
        {scope.renderProfile?.(profileItem, v => { buildWith(v); output(undefined) })}
        <Checkbox checked={repo} disabled={busy} onChange={e => checkout(e.target.checked)}>运行时选择仓库提交</Checkbox>
        {!hasRepository && <ProjectLink project={project.id} panel="repos" label="登记项目仓库" />}
      </div>}
      {draft.nodes[0]?.parameters?.map(p => <div className={s.field} key={p.name}>
        默认{p.kind === 'repository' ? '仓库提交' : '部署产物'}（可留空，运行时选择）
        {scope.renderResource(p, p.default ?? undefined, p.kind === 'repository' ? setLock : setHistory, busy)}
      </div>)}
      {build && profileItem && <>
        <strong>构建服务器 · {scope.machineName(profileItem.machine)}</strong>
        {profileItem.script && <details><summary>构建脚本 · 超时 {profileItem.timeout} 秒</summary><pre className={s.wrap}>{profileItem.script}</pre></details>}
        <VariableContext client={client} machine={profileItem.machine} />
      </>}
      {deploy && destination && <VariableContext client={client} machine={destination.machine} deploy />}
      <div className={s.field}>自动化触发来源（可选）
        <Select aria-label="自动化触发来源" mode="multiple" value={sources} onChange={allow} disabled={busy}
          options={named(channels).filter(v => v.value !== 'MANUAL')} placeholder="默认仅允许手动运行" />
        {!!sources.length && <span className={s.muted}>发布后在触发规则中配置来源并启用。手动入口保留。</span>}
      </div>
      <div className={s.note}>{draft.nodes.map(n => title(n, steps)).join(' → ')}
        {recipe === 'SIMPLE' && <div>无需仓库或服务器，可直接发布并手动运行。打开画布可插入更多步骤。</div>}
        {deploy && destination && <div>
          {destination.stage === 'production' && <Tag color="orange">生产环境</Tag>}
          {build && profileItem && (destination.machine.target === profileItem.machine.target ? '同机部署' : '跨机部署')}{' '}
          {scope.machineName(destination.machine)} → {destination.path}
        </div>}
      </div>
      {(needsBuild || needsTarget || needsProduct) && <div className={s.actions}>
        <span>可以先创建草稿。发布前请补齐{[needsBuild && '构建配置', needsProduct && '构建产物', needsTarget && '部署服务'].filter(Boolean).join('、')}。</span>
        {(needsBuild || needsProduct) && !scope.renderProfile && <span>请联系有构建配置权限的项目管理员。</span>}
        {needsTarget && canReadArtifacts && <ProjectLink project={project.id} panel="services" label="管理项目服务" />}
      </div>}
      {targetId && deploy && !initialTarget && !destination && <Alert type="warning" title="指定服务不在当前可用目标中，请重新选择。" />}
      {profileId && build && !initialProfile && !profileItem && <Alert type="warning" title="指定构建配置已不可用，请重新选择。" />}
      {error && <Alert type="error" title={error} />}
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!label.trim() || !available[recipe]} onClick={() => void run(async () => {
          const result = await client.call('graphSave', { id: '', projectId: project.id, name: label.trim(), draft, revision: 0, requestId })
          saved(result.id)
        })}>创建并编辑执行链</Button>
        <Button disabled={busy} onClick={() => dirty ? discard(cancel) : cancel()}>取消</Button>
      </div>
    </div>
  </Panel>
}

export default function ProjectChains(props: Props) {
  const { project, client, account, canReadArtifacts } = props
  const { params, replaceQuery } = useNavigation()
  const read = account.scoped.includes('engine.read')
  const grants = useRead(client, 'capabilities', account.permissions.includes('engine.create'))
  const create = !!grants.data?.objects.some(o => o.module === 'projects' && o.id === project.id && o.actions.includes('projects.manage'))
  const list = useRead(client, 'graphList', read)
  const [modal, show] = useState<{ id: string; tab: string }>()
  const [creating, start] = useState(params.has('profileId') || params.has('targetId') && canReadArtifacts)
  const profileId = params.getAll('profileId').length === 1 ? params.get('profileId')! : ''
  const targetId = params.getAll('targetId').length === 1 ? params.get('targetId')! : ''
  const chain = params.getAll('chain').length === 1 ? params.get('chain')! : ''
  const id = modal?.id ?? chain
  const query = useQuery(client, 'graphDetail', { id, version: 0 }, !!id && read)
  const record = query.data
  const items = list.data?.filter(v => v.projectId === project.id)
  const newForm = !id && create && creating
  const active = read && (!!id || newForm)
  const catalog = useRead(client, 'graphSteps', active && !modal)
  const builds = useQuery(client, 'deliveryBuilds', { id: project.id }, active)
  const [profiles, update] = useState<BuildProfile[]>()
  const detail = useQuery(client, 'projectDetail', { id: project.id }, active)
  const servers = detail.data ? machines(detail.data) : []
  const targets = useQuery(client, 'deployTargets', { id: project.id }, active && canReadArtifacts)
  const repos = useQuery(client, 'repositories', { id: project.id }, newForm)
  const scope: ChainScope = { id: project.id, name: project.name, graphs: items ?? [], profiles: profiles ?? builds.data?.profiles ?? [],
    current: id, refreshGraphs: list.reload,
    targets: targets.data?.targets ?? [], canReadArtifacts,
    canBuild: !!builds.data?.canBuild, canDeploy: !!targets.data?.canDeploy, canExecute: !!targets.data?.canExecute,
    loading: !builds.data && !builds.error || canReadArtifacts && !targets.data && !targets.error,
    renderAttempt: (attempt, run, build) => <ProjectChainsAttempt key={attempt.operation} client={client} projectId={project.id}
      id={attempt.operation} run={run} build={build} iteration={attempt.iteration} />,
    renderSelection: (kind, id) => <ProjectChainsSelection client={client} projectId={project.id} kind={kind} id={id} />,
    renderVariables: (ports, action) => <ProjectChainsVariables client={client} projectId={project.id} ports={ports} {...action} />,
    machineName: machine => servers.find(v => v.value === machine.reference && v.use.target === machine.target)?.label ?? machine.target,
    refresh: () => { update(undefined); builds.reload(); targets.reload(); detail.reload() },
    renderProfile: builds.data?.canConfigure ? (profile, change) =>
      <ProjectChainsProfile client={client} project={project} profile={profile} bind={saved => {
        update([...scope.profiles.filter(v => v.id !== saved.id), saved])
        detail.reload()
        change(pin(saved))
      }} /> : undefined,
    renderResource: (port, value, change, busy) => (port.kind === 'repository' || port.kind === 'artifact' && canReadArtifacts) &&
      <ProjectChainsInputs client={client} projectId={project.id} port={port} value={value} change={change} busy={busy} /> }
  const keys = ['chain', 'targetId', 'profileId'].filter(key => params.has(key))
  const invalid = keys.length > 0 && (params.getAll('project').length !== 1 || params.get('project') !== project.id ||
    params.has('chain') && keys.length > 1 || params.has('targetId') && !canReadArtifacts ||
    keys.some(key => params.getAll(key).length !== 1 || !/^[A-Z2-7]{26}$/.test(params.get(key)!)))
  const error = invalid ? '执行链或部署目标链接不明确。' : query.error || catalog.error || list.error
  const resourceError = builds.error || targets.error || repos.error
  function open(next: string) {
    start(false)
    show(undefined)
    if (!next) update(undefined)
    replaceQuery(q => {
      q.set('project', project.id)
      q.delete('targetId')
      q.delete('profileId')
      q.delete('recipe')
      if (next) q.set('chain', next)
      else q.delete('chain')
    })
    void list.reload()
  }
  if (!read) return <Alert type="info" title="需要执行图查看权限才能进入项目执行链。" />
  if (error || record && record.projectId !== project.id) return <Alert type="warning" title={error || '此执行链不属于当前项目或已失去权限。'}
    action={<Button onClick={() => { query.reload(); void catalog.reload(); open('') }}>返回并刷新</Button>} />
  const ready = catalog.data && (builds.data || builds.error) && (!canReadArtifacts || targets.data || targets.error)
  return <ProjectScope.Provider value={scope}>
    <div className={s.stack}>
      {resourceError && <Alert type="warning" title={'部分项目配置暂不可用 · ' + resourceError} />}
      {chain ? (record && catalog.data ? <div className={c.editor}>
        <Suspense fallback={<LoadState state="loading" />}>
          <GraphEditor context={props} initialRecord={{ ...record, draft: { nodes: record.draft.nodes ?? [], edges: record.draft.edges ?? [] } }}
            catalog={catalog.data} create={create} close={() => open('')} />
        </Suspense>
      </div> : <LoadState state="loading" />) : <>
        {grants.error && <Alert type="warning" title={grants.error} action={<Button onClick={grants.reload}>重新核对权限</Button>} />}
        {!newForm && <Panel title={'项目执行链 · ' + (items?.length ?? 0)} extra={<div className={s.actions}>
          {create && !newForm && <Button type="primary" icon={<PlusOutlined />} onClick={() => start(true)}>新建执行链</Button>}
          <Button onClick={list.reload}>刷新</Button>
        </div>}>
          {!items ? <LoadState state="loading" /> : !items.length ?
            <div>{create ? '新建普通执行链可直接试运行，也可以通过预设连接仓库、构建配置和部署服务。' : '暂无可见执行链。新建需要项目管理和执行图创建权限。'}</div> :
            items.map(v => <div className={s.row} key={v.id}>
              <div className={s.grow}><strong>{v.name}</strong>
                <div><Tag color={v.latest ? 'green' : 'default'}>{v.latest ? '已发布 v' + v.latest : '未发布'}</Tag>
                  {v.revision !== v.publishedRevision && '草稿修订 ' + v.revision}</div>
              </div>
              <div className={s.grow}>{v.recent ? <>最近运行 · {runStatus(v.recent.status)}
                <div className={s.muted}>{new Date(v.recent.startedAt).toLocaleString()}</div></> : '尚未运行'}</div>
              <div className={s.actions}>
                <Button type={v.latest ? 'default' : 'primary'} onClick={() => open(v.id)}>打开画布</Button>
                {!!v.latest && <>
                  <Button type="primary" icon={<PlayCircleOutlined />} onClick={() => show({ id: v.id, tab: 'runs' })}>运行与记录</Button>
                  <Button onClick={() => show({ id: v.id, tab: 'rules' })}>触发规则</Button>
                  <Button onClick={() => show({ id: v.id, tab: 'versions' })}>版本历史</Button>
                </>}
              </div>
            </div>)}
        </Panel>}
        {newForm && (ready && catalog.data && (repos.data || repos.error) ?
          <NewChain {...props} scope={scope} steps={catalog.data} hasRepository={!!repos.data?.set.items.length}
            targetId={targetId} profileId={profileId} saved={open} cancel={() => open('')} /> : <LoadState state="loading" />)}
        {modal && (record ? <Runs context={props} base={record} tab={modal.tab} close={() => { show(undefined); void list.reload() }} /> : <LoadState state="loading" />)}
      </>}
    </div>
  </ProjectScope.Provider>
}
