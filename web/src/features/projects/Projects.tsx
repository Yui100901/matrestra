import { lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { ApartmentOutlined, AppstoreOutlined, ArrowLeftOutlined, BranchesOutlined,
  ControlOutlined, DeploymentUnitOutlined, FolderOpenOutlined, PlusOutlined,
  ReloadOutlined, SettingOutlined } from '@ant-design/icons'
import { features } from '@features'
import type { Project, ProjectChange, ProjectEnvironment } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import NameEditor from '../../patterns/NameEditor'
import NextStep from '../../patterns/NextStep'
import CopyableID from '../../patterns/CopyableID'
import type { Context } from '../account/Workspace'
import { deliveryPanel, mainSection, projectScope } from './projectSections'
import { initialSections } from './initialSections'
import { VariableScope } from './VariableScope'
import ProjectCollection from './ProjectCollection'
import ProjectEditor from './ProjectEditor'
import ProjectReview, { type Review } from './ProjectReview'
import s from '../../patterns/Fields.module.css'
import css from './Workspace.module.css'

const Resources = lazy(() => import('./ProjectResources'))
const InitialProject = lazy(() => import('./InitialProject'))
const VariableSets = lazy(() => import('./VariableSets'))
const Values = lazy(() => import('./Settings').then(m => ({ default: m.Values })))
const sections = ['overview', 'environments', 'resources', 'settings', 'delivery', 'initial']
const icons = {
  overview: <SettingOutlined />, chains: <ApartmentOutlined />, services: <AppstoreOutlined />, repos: <BranchesOutlined />,
  artifacts: <DeploymentUnitOutlined />, settings: <ControlOutlined />,
}
type Edit = { action: 'environment'; title: string; name: string; env?: ProjectEnvironment }

export default function Projects(props: Context) {
  const { params, replaceQuery, workspace } = useNavigation()
  const [deleted, removed] = useState(false)
  const values = params.getAll('project')
  if (values.length !== 1 || !values[0]?.trim() || values[0] !== values[0].trim() ||
    !props.account.scoped.includes('projects.read')) return <ProjectCollection {...props} deleted={deleted} />
  return <ProjectWorkspace key={values[0]} {...props} onDelete={() => {
    workspace.project = null
    removed(true)
    replaceQuery(q => {
      for (const key of [...q.keys()]) q.delete(key)
      q.set('project', '')
    })
  }} />
}

function ProjectWorkspace(props: Context & { onDelete: () => void }) {
  const { client } = props
  const { params, links, navigate, replaceQuery, returnPath, returnFromProjectList, localReturn } = useNavigation()
  const source = params.getAll('from').length === 1 && params.get('from')
  const back = links.find(v => source === 'scenes' && v.id === source)
  const fromList = returnFromProjectList && !back
  const internal = returnPath === '/console/projects' && !back
  useEffect(() => {
    if (internal) localReturn(true)
    return () => localReturn(false)
  }, [internal, localReturn])
  const [pinned] = useProjectTarget()
  const grants = useRead(client, 'capabilities')
  const query = useQuery(client, 'projectDetail', { id: pinned ?? '' }, !!pinned)
  const detail = query.data?.project.id === pinned && !query.data?.project.retired ? query.data : undefined
  const current = detail?.project
  const error = query.error || (query.data && !detail ? '请重新核对项目编号。' : '')
  useProjectAddress(pinned, current, !!error)
  const action = useAction()
  const [snapshot, editProject] = useState<Project>()
  const [edit, setEdit] = useState<Edit>()
  const [review, setReview] = useState<Review>()
  const [notice, notify] = useState('')
  useDraft(!!edit && edit.name !== (edit.env?.name ?? ''))

  const allowed = (point: string) => !!grants.data?.objects.some(o =>
    o.module === point.split('.')[0] && o.id === pinned && o.actions.includes(point))
  const manage = allowed('projects.manage')
  const present = (id: string) => links.some(v => v.id === id)
  const settings = allowed('projects.settings')
  const delivery = present('delivery') && allowed('delivery.read')
  const graph = delivery && props.account.scoped.includes('engine.read')
  const blocked = (key: string) => key === 'settings' && !settings ||
    key === 'delivery' && !delivery
  const area = params.get('tab') ?? (graph && !back ? 'delivery' : 'overview')
  const tab = params.getAll('tab').length <= 1 && sections.includes(area) && !blocked(area) ? area : ''
  const env = params.get('environment') ?? ''
  const environment = detail?.environments.find(e => e.id === env)
  const invalid = params.has('environment') && (params.getAll('environment').length !== 1 || !environment)
  const deliveryModule = delivery ? features.find(v => v.id === 'delivery') : undefined
  const ExecutionSettings = deliveryModule?.ExecutionSettings
  const DeliverySummary = deliveryModule?.ProjectSummary
  const Delivery = deliveryModule?.ProjectPanel

  const artifacts = delivery && allowed('delivery.artifacts')
  const setup = initialSections(!!deliveryModule?.InitialResources, allowed)
  const quick = delivery ? {
    ...(graph && { chains: '执行图' }),
    ...(artifacts && { services: '服务', artifacts: '产物' }),
    repos: '仓库',
  } : {}
  const navigation = {
    ...quick, ...(settings && { settings: '环境变量' }), overview: '项目配置',
  }
  const panel = tab === 'delivery' ? deliveryPanel(params) : ''
  const active = panel === 'artifacts' && params.has('artifact') ? 'chains' : mainSection(panel || tab)
  function address(next: string, value: string) {
    const q = new URLSearchParams({ project: pinned ?? '' })
    const scope = projectScope(params, pinned ?? undefined)
    if (!sections.includes(next)) { q.set('panel', next); next = 'delivery' }
    q.set('tab', next)
    if (value) q.set('environment', value)
    if (scope.from) q.set('from', scope.from)
    if (scope.focusService) q.set('focusService', scope.focusService)
    return q
  }
  function switchTo(next: string, value = env, adding = false) {
    requestLeave(() => {
      action.clear()
      notify('')
      replaceQuery(q => {
        for (const key of [...q.keys()]) q.delete(key)
        address(next, value).forEach((v, k) => q.set(k, v))
        if (adding) q.set('create', 'reference')
      })
    })
  }
  function refresh() {
    action.clear()
    query.reload()
    void grants.reload()
  }
  function changed(p: Project) {
    editProject(undefined)
    setEdit(undefined)
    setReview(undefined)
    if (p.retired) { props.onDelete(); return }
    notify(p.name + ' 已保存 · 修订 ' + p.revision)
    refresh()
  }
  function save() {
    if (!edit || !current) return
    const change: ProjectChange = {
      action: edit.action, name: edit.name.trim(), projectId: current.id, revision: current.revision,
      environment: edit.env?.id, environmentRevision: edit.env?.revision,
    }
    void action.run(async () => changed(await client.call('projectApply', { change, token: '' })))
  }
  function remove(project: Project) {
    const change = { action: 'delete', projectId: project.id, revision: project.revision }
    void action.run(async () => setReview({ change, impact: await client.call('projectPreview', change) }))
  }

  const returnButton = <Button type="text" aria-label="返回项目列表" title="返回项目列表" icon={<ArrowLeftOutlined />}
    onClick={() => fromList ? history.back() : navigate('/console/projects')}>返回项目列表</Button>
  const overview = tab === 'overview'
  if (tab === 'initial' && current && detail && grants.data) {
    return <Suspense fallback={<LoadState state="loading" />}>
      <InitialProject client={client} account={props.account} back={returnButton} detail={detail} sections={setup}
        release={graph && manage && artifacts && props.account.permissions.includes('engine.create')} />
    </Suspense>
  }
  const refs = detail?.references.filter(r => !env || r.environment === env) ?? []
  const envs = detail?.environments ?? []
  const visibleEnvs = envs
  return <div className={s.stack}>
    {(!current || !grants.data) && <PageHeader title="项目管理" actions={returnButton} />}
    {notice && <Alert type="success" title={notice} closable={{ onClose: () => notify('') }} />}
    {back && <div className={s.actions}>
      {current && <span className={s.wrap}>已选择「{current.name}」</span>}
      <PageLink to={back.id} params={current ? { project: current.id, ...(!invalid && env && { environment: env }) } : undefined}
        label={current ? '返回' + back.label + '并选中' : '返回' + back.label} />
    </div>}
    {error && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
    {(error || grants.error) && <NextStep kind="error" message={error || grants.error} retry={refresh} />}
    {action.error && !edit && <Alert type="error" title={action.error} />}
    {(!current || !grants.data) && !error && !grants.error && <LoadState state="loading" />}
    {current && detail && grants.data && <>
      <header className={css.context}>
        <div className={css.top}>
          {returnButton}
          <div className={css.actions}>
            {manage && <Button type="text" onClick={() => requestLeave(() => {
              action.clear()
              editProject(current)
            })}>编辑项目信息</Button>}
            {manage && overview && <Button type="text" danger onClick={() => remove(current)}>预览删除</Button>}
            <Button type="text" aria-label="刷新项目" title="刷新项目" icon={<ReloadOutlined />} onClick={() => requestLeave(refresh)} />
          </div>
        </div>
        <div className={css.header}>
          <div className={css.project}>
            <span className={css.avatar}><FolderOpenOutlined /></span>
            <div>
              <h1 title={current.name}>{current.name}</h1>
              <div className={css.actions}>
                <CopyableID value={current.id} label="复制项目编号" />

              </div>
            </div>
          </div>
          <label className={css.environment}>当前环境
            <Select aria-label="当前环境" value={invalid ? undefined : env} placeholder="请重新选择"
              options={[{ value: '', label: '项目默认' }, ...envs.map(e => ({ value: e.id, label: e.name }))]}
              onChange={value => switchTo(panel || tab || 'overview', value)} />
          </label>
        </div>
        <nav aria-label="项目分区" className={css.sections}>
          {Object.entries(navigation).map(([key, label]) => (
            <a key={key} href={'/console/projects?' + address(key, invalid ? '' : env)} aria-label={label}
              aria-current={key === active ? 'page' : undefined} onClick={event => {
                if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
                event.preventDefault()
                if (key !== active || invalid || (panel && panel !== key) || params.has('chain') || (key === 'overview' && !overview)) {
                  if (tab === 'delivery' && Object.hasOwn(quick, key)) navigate(event.currentTarget.getAttribute('href')!)
                  else switchTo(key, invalid ? '' : env)
                }
              }}>{icons[key as keyof typeof icons]}<span>{label}</span></a>
          ))}
        </nav>
      </header>
      {invalid || !tab ? <Alert type="warning" showIcon title={invalid ?
        '链接中的环境不存在或不明确，请重新选择环境。' : '此项目分区不可用或未授权，请重新选择。'} /> :
        <Suspense fallback={<LoadState state="loading" />}>
          {overview && <>
            {current.description && <p className={css.description}>{current.description}</p>}
            <div className={s.actions}>
              {!back && !!setup.length && <Button onClick={() => switchTo('initial','')}>配置初始资源</Button>}
              <Button onClick={() => switchTo('resources')}>关联资源 · {refs.length}</Button>
              <PageLink to="ai" params={{ project: current.id }} label="助手诊断本项目" />
              <PageLink to="servers" label="服务器管理" newTab />
              {ExecutionSettings && props.account.permissions.includes('platform.modules') &&
                <PageLink to="modules" params={{ module: 'delivery', view: 'detail' }} label="系统执行默认值" />}
              {artifacts && allowed('delivery.protect') &&
                <PageLink to="projects" params={{ project:current.id, tab:'delivery', panel:'protection' }} label="数据保护" />}
              {artifacts && allowed('delivery.migrate') &&
                <PageLink to="projects" params={{ project:current.id, tab:'delivery', panel:'migrations' }} label="作业迁移" />}
            </div>
          </>}
          {(overview || tab === 'environments') && <div className={overview ? css.overview : s.stack}>
            <Panel title="项目环境" extra={manage &&
              <Button aria-label="新增环境" icon={<PlusOutlined />} onClick={() => setEdit({ action: 'environment', title: '新增环境', name: '' })}>新增环境</Button>}>
              {!envs.length && <p className={s.muted}>创建测试或生产环境后，可以分别设置变量和关联服务器。</p>}
              {visibleEnvs.map(e => <div className={s.row} key={e.id}>
                <div className={s.grow}><strong>{e.name}</strong><div className={s.muted}>环境修订 {e.revision}</div></div>
                {e.id === env ? <Status>当前环境</Status> : <Button onClick={() => switchTo(tab, e.id)}>选择环境</Button>}
                {settings && <Button onClick={() => switchTo('settings', e.id)}>管理变量</Button>}
                {manage && <Button onClick={() => setEdit({ action: 'environment', title: '编辑环境', name: e.name, env: e })}>编辑环境</Button>}
              </div>)}
            </Panel>
            {overview && ExecutionSettings && <ExecutionSettings key={current.id} client={client} projectId={current.id} />}
            {overview && DeliverySummary && <DeliverySummary client={client} projectId={current.id} environment={env} />}
          </div>}
          {tab === 'resources' && <Resources key={JSON.stringify([env, params.get('create')])} client={client} account={props.account} detail={detail}
            env={env} changeEnvironment={v => switchTo(tab, v, true)} canLink={allowed('projects.link')} saved={changed} />}
          {tab === 'settings' && params.has('variableSet') && <VariableSets key={current.id} projectId={current.id} account={props.account} client={client} />}
          {tab === 'settings' && !params.has('variableSet') && <div className={s.stack}>
            <div className={css.variableScope}>
              <strong>{environment ? '环境变量 · ' + environment.name : '项目变量'}</strong>
              <span className={s.muted}>{environment ? '此环境的同名变量优先于项目默认值。' :
                '当前值对项目各环境生效。切换上方环境可单独覆盖。'}</span>
              <Button onClick={() => requestLeave(() => replaceQuery(q => q.set('variableSet', 'all')))}>变量集合</Button>
              {environment && <Button onClick={() => switchTo('settings', '')}>项目变量</Button>}
              {manage && !envs.length && <Button onClick={() => setEdit({ action: 'environment', title: '新增环境', name: '' })}>新增环境</Button>}
            </div>
            <Values key={env} account={props.account} client={client} scope={{ projectId: current.id, environment: env }}
              label={current.name + ' / ' + (environment?.name ?? '项目默认')} />
          </div>}
          {tab === 'delivery' && environment && panel === 'chains' && <div className={s.note}>
            当前环境为「{environment.name}」，构建和部署使用所选服务器或目标所属环境的变量。
          </div>}
          {tab === 'delivery' && Delivery && <VariableScope.Provider value={{ settings, environments: envs }}>
            <Delivery key={env} {...props} project={current} embedded />
          </VariableScope.Provider>}
        </Suspense>}
    </>}
    {manage && snapshot && snapshot.id === current?.id && <ProjectEditor client={client} project={snapshot}
      canRead saved={changed} close={() => editProject(undefined)} reload={refresh} />}
    {edit && <NameEditor title={edit.title} label="环境名称"
      value={edit.name} limit={100} change={name => { action.clear(); setEdit({ ...edit, name }) }}
      busy={action.busy} error={action.error} submit={save} close={() => { setEdit(undefined); action.clear() }} />}
    {review && current && <ProjectReview client={client} project={current} review={review}
      close={() => setReview(undefined)} saved={changed} />}
  </div>
}
