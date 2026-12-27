import { lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { ApartmentOutlined, AppstoreOutlined, ArrowLeftOutlined, BranchesOutlined, CloudServerOutlined,
  CodeOutlined, ControlOutlined, DeploymentUnitOutlined, FolderOpenOutlined, LinkOutlined, PlusOutlined,
  ReloadOutlined, SettingOutlined, TableOutlined, ContainerOutlined } from '@ant-design/icons'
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
import { deliveryPanel, mainSection } from './projectSections'
import { VariableScope } from './VariableScope'
import ProjectCollection from './ProjectCollection'
import ProjectReview, { type Review } from './ProjectReview'
import ProjectSetup from './ProjectSetup'
import s from '../../patterns/Fields.module.css'
import css from './Workspace.module.css'

const Resources = lazy(() => import('./ProjectResources'))
const Values = lazy(() => import('./Settings').then(m => ({ default: m.Values })))
const sections = ['overview', 'environments', 'resources', 'settings', 'delivery', 'containers']
const icons = {
  overview: <TableOutlined />, chains: <ApartmentOutlined />, services: <AppstoreOutlined />, repos: <BranchesOutlined />,
  hosts: <CloudServerOutlined />, builds: <CodeOutlined />, artifacts: <DeploymentUnitOutlined />, settings: <ControlOutlined />,
  environments: <SettingOutlined />, resources: <LinkOutlined />, containers: <ContainerOutlined />,
}
type Edit = { action: 'rename' | 'environment'; title: string; name: string; env?: ProjectEnvironment }

export default function Projects(props: Context) {
  const { params, replaceQuery, workspace } = useNavigation()
  const [deleted, removed] = useState(false)
  if (params.getAll('create').length === 1 && params.get('create') === 'setup' &&
    props.account.permissions.includes('projects.create') && props.account.scoped.includes('projects.read')) {
    return <ProjectSetup {...props} />
  }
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
  const [edit, setEdit] = useState<Edit>()
  const [review, setReview] = useState<Review>()
  const [notice, notify] = useState('')
  useDraft(!!edit && edit.name !== (edit.action === 'rename' ? current?.name : edit.env?.name ?? ''))

  const allowed = (point: string) => !!grants.data?.objects.some(o =>
    o.module === point.split('.')[0] && o.id === pinned && o.actions.includes(point))
  const manage = allowed('projects.manage')
  const present = (id: string) => links.some(v => v.id === id)
  const settings = allowed('projects.settings')
  const delivery = present('delivery') && allowed('delivery.read')
  const containers = delivery && allowed('delivery.artifacts') && present('containers') && allowed('containers.read')
  const blocked = (key: string) => key === 'settings' && !settings ||
    key === 'delivery' && !delivery || key === 'containers' && !containers
  const area = params.get('tab') ?? 'overview'
  const tab = params.getAll('tab').length <= 1 && sections.includes(area) && !blocked(area) ? area : ''
  const env = params.get('environment') ?? ''
  const environment = detail?.environments.find(e => e.id === env)
  const invalid = params.has('environment') && (params.getAll('environment').length !== 1 || !environment)
  const deliveryModule = delivery ? features.find(v => v.id === 'delivery') : undefined
  const DeliverySummary = deliveryModule?.ProjectSummary
  const Delivery = deliveryModule?.ProjectPanel
  const Containers = containers ? features.find(v => v.id === 'containers')?.ProjectPanel : undefined

  const artifacts = delivery && allowed('delivery.artifacts')
  const quick = delivery ? {
    ...(props.account.scoped.includes('engine.read') && { chains: '执行链' }),
    ...(artifacts && { services: '项目服务' }),
    repos: '仓库', hosts: '服务器', builds: '构建',
    ...(artifacts && { artifacts: '产物与部署' }),
  } : {}
  const navigation = {
    overview: '概览', ...quick, ...(settings && { settings: '环境变量' }),
    environments: '环境', resources: '关联资源', ...(containers && { containers: '容器' }),
  }
  const panel = tab === 'delivery' ? deliveryPanel(params) : ''
  const active = panel ? mainSection(panel) : tab
  function address(next: string, value: string) {
    const q = new URLSearchParams({ project: pinned ?? '' })
    if (!sections.includes(next)) { q.set('panel', next); next = 'delivery' }
    if (next !== 'overview') q.set('tab', next)
    if (value) q.set('environment', value)
    if (back) q.set('from', back.id)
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
  const scope = { project: pinned ?? '', ...(env && { environment: env }) }
  const refs = detail?.references.filter(r => !env || r.environment === env) ?? []
  const envs = detail?.environments ?? []
  const visibleEnvs = overview ? environment ? [environment] : envs.slice(0, 3) : envs
  return <div className={s.stack}>
    {(!current || !grants.data) && <PageHeader title="项目工作台" actions={returnButton} />}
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
            {manage && overview && <>
              <Button type="text" onClick={() => setEdit({ action: 'rename', title: '修改项目名称', name: current.name })}>重命名</Button>
              <Button type="text" danger onClick={() => remove(current)}>预览删除</Button>
            </>}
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
                <span>{manage ? '可管理' : '可查看'} · 修订 {current.revision}</span>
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
                if (key !== active || invalid || (panel && panel !== key) || params.has('chain')) {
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
            <div className={css.summary}>
              <div className={css.counts}>
                <span>环境 <strong>{envs.length}</strong></span>
                <span>关联资源 <strong>{refs.length}</strong></span>
                <span>服务器 <strong>{new Set(refs.filter(v => v.resource.kind === 'server' && !v.resource.retired && !v.resource.historical).map(v => v.resource.id)).size}</strong></span>
              </div>
              <div className={s.actions}>
                {settings && <PageLink to="projects" params={{ ...scope, tab: 'settings' }} label="查看变量" />}
                {Object.hasOwn(quick, 'chains') && <Button type="primary" onClick={() => switchTo('chains')}>进入项目执行链</Button>}
              </div>
            </div>
            {DeliverySummary && <DeliverySummary client={client} projectId={current.id} environment={env} />}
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
              {visibleEnvs.length < envs.length && <Button onClick={() => switchTo('environments')}>查看全部环境</Button>}
            </Panel>
            {overview && <Panel title="资源引用" extra={<Button onClick={() => switchTo('resources')}>查看关联资源</Button>}>
              {refs.slice(0, 3).map(r => <div key={r.id} className={s.row}>{r.resource.name} · {r.entry}</div>)}
              {!refs.length && <span className={s.muted}>暂无可见的资源引用</span>}
            </Panel>}
          </div>}
          {tab === 'resources' && <Resources key={JSON.stringify([env, params.get('create')])} client={client} account={props.account} detail={detail}
            env={env} changeEnvironment={v => switchTo(tab, v, true)} canLink={allowed('projects.link')} saved={changed} />}
          {tab === 'settings' && <div className={s.stack}>
            <div className={css.variableScope}>
              <strong>{environment ? '环境变量 · ' + environment.name : '项目变量'}</strong>
              <span className={s.muted}>{environment ? '此环境的同名变量优先于项目默认值。' :
                '当前值对项目各环境生效。切换上方环境可单独覆盖。'}</span>
              {environment && <Button onClick={() => switchTo('settings', '')}>项目变量</Button>}
              {manage && !envs.length && <Button onClick={() => setEdit({ action: 'environment', title: '新增环境', name: '' })}>新增环境</Button>}
            </div>
            <Values key={env} account={props.account} client={client} scope={{ projectId: current.id, environment: env }}
              label={current.name + ' / ' + (environment?.name ?? '项目默认')} />
          </div>}
          {(tab === 'delivery' || tab === 'containers') && environment && <div className={s.note}>
            当前环境为「{environment.name}」，构建和部署使用所选服务器或目标所属环境的变量。
          </div>}
          {tab === 'delivery' && Delivery && <VariableScope.Provider value={{ settings, environments: envs }}>
            <Delivery key={env} {...props} project={current} embedded />
          </VariableScope.Provider>}
          {tab === 'containers' && Containers && <Containers key={env} {...props} project={current} embedded />}
        </Suspense>}
    </>}
    {edit && <NameEditor title={edit.title} label={edit.action === 'environment' ? '环境名称' : '项目名称'}
      value={edit.name} limit={100} change={name => { action.clear(); setEdit({ ...edit, name }) }}
      busy={action.busy} error={action.error} submit={save} close={() => { setEdit(undefined); action.clear() }} />}
    {review && current && <ProjectReview client={client} project={current} review={review}
      close={() => setReview(undefined)} saved={changed} />}
  </div>
}
