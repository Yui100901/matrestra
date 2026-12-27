import { lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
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
import ProjectCollection from './ProjectCollection'
import ProjectReview, { type Review } from './ProjectReview'
import ProjectSetup from './ProjectSetup'
import s from '../../patterns/Fields.module.css'
import css from './Workspace.module.css'

const Resources = lazy(() => import('./ProjectResources'))
const Values = lazy(() => import('./Settings').then(m => ({ default: m.Values })))
const sections = {
  overview: '概览', environments: '环境', resources: '关联资源', settings: '配置', delivery: '交付', containers: '容器',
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
  const { params, links, navigate, replaceQuery, returnPath, localReturn } = useNavigation()
  const source = params.getAll('from').length === 1 && params.get('from')
  const back = links.find(v => (source === 'scenes' || source === 'delivery') && v.id === source)
  const fromList = returnPath === '/console/projects' && !back
  useEffect(() => {
    if (fromList) localReturn(true)
    return () => localReturn(false)
  }, [fromList, localReturn])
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
  const settings = present('settings') && allowed('projects.settings')
  const delivery = present('delivery') && allowed('delivery.read')
  const containers = delivery && allowed('delivery.artifacts') && present('containers') && allowed('containers.read')
  const blocked = (key: string) => key === 'settings' && !settings ||
    key === 'delivery' && !delivery || key === 'containers' && !containers
  const area = params.get('tab') ?? 'overview'
  const tab = params.getAll('tab').length <= 1 && Object.hasOwn(sections, area) && !blocked(area) ? area : ''
  const env = params.get('environment') ?? ''
  const environment = detail?.environments.find(e => e.id === env)
  const invalid = params.has('environment') && (params.getAll('environment').length !== 1 || !environment)
  const deliveryModule = delivery ? features.find(v => v.id === 'delivery') : undefined
  const DeliverySummary = deliveryModule?.ProjectSummary
  const Delivery = deliveryModule?.ProjectPanel
  const Containers = containers ? features.find(v => v.id === 'containers')?.ProjectPanel : undefined

  const quick = delivery ? {
    chains: '执行链', ...(allowed('delivery.artifacts') && { services: '项目服务' }),
    repos: '仓库', hosts: '服务器', builds: '构建',
  } : {}
  const { overview: summaryLabel, ...rest } = sections
  const navigation = { overview: summaryLabel, ...quick, ...rest }
  const active = tab === 'delivery' && Object.hasOwn(quick, params.get('panel') || '') ? params.get('panel') : tab
  function address(next: string, value: string) {
    const q = new URLSearchParams({ project: pinned ?? '' })
    if (Object.hasOwn(quick, next)) { q.set('panel', next); next = 'delivery' }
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

  const returnButton = <Button onClick={() => fromList ? history.back() : navigate('/console/projects')}>返回项目列表</Button>
  const overview = tab === 'overview'
  const scope = { project: pinned ?? '', ...(env && { environment: env }) }
  const refs = detail?.references.filter(r => !env || r.environment === env) ?? []
  const envs = detail?.environments ?? []
  const visibleEnvs = overview ? environment ? [environment] : envs.slice(0, 3) : envs
  return <div className={s.stack}>
    <PageHeader title="项目工作台" actions={<>
      {(!current || !grants.data) && returnButton}
      <Button aria-label="刷新项目" title="刷新项目" icon={<ReloadOutlined />} onClick={() => requestLeave(refresh)} />
    </>} />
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
      <div className={css.context}>
        <div className={css.project}>
          <h2 title={current.name}>{current.name}</h2>
          <div className={s.actions}>
            <CopyableID value={current.id} label="复制项目编号" />
            <Status>{manage ? '可管理' : '可查看'} · 修订 {current.revision}</Status>
          </div>
        </div>
        <label className={css.environment}>当前环境
          <Select aria-label="当前环境" value={invalid ? undefined : env} placeholder="请重新选择"
            options={[{ value: '', label: '项目默认' }, ...envs.map(e => ({ value: e.id, label: e.name }))]}
            onChange={value => switchTo(active || 'overview', value)} />
        </label>
        {returnButton}
        {manage && <div className={s.actions}>
          <Button onClick={() => setEdit({ action: 'rename', title: '修改项目名称', name: current.name })}>重命名</Button>
          <Button danger onClick={() => remove(current)}>预览删除</Button>
        </div>}
      </div>
      <nav aria-label="项目分区" className={css.sections}>
        {Object.entries(navigation).filter(([key]) => !blocked(key)).map(([key, label]) => (
          <a key={key} href={'/console/projects?' + address(key, invalid ? '' : env)}
            aria-current={key === active ? 'page' : undefined} onClick={event => {
              if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
              event.preventDefault()
              if (key !== active || invalid) switchTo(key, invalid ? '' : env)
            }}>{label}</a>
        ))}
      </nav>
      {invalid || !tab ? <Alert type="warning" showIcon title={invalid ?
        '链接中的环境不存在或不明确，请重新选择环境。' : '此项目分区不可用或未授权，请重新选择。'} /> :
        <Suspense fallback={<LoadState state="loading" />}>
          {overview && <div className={s.stack}>
            {current.description && <p className={s.wrap}>{current.description}</p>}
            <div className={s.actions}>
              {delivery && <Button type="primary" onClick={() => switchTo('chains')}>进入项目执行链</Button>}
              <span>环境 {envs.length} 个 · 可见资源引用 {refs.length} 条</span>
              {settings && <PageLink to="settings" params={scope} label="查看配置" />}
              {containers && <PageLink to="containers" params={scope} />}
            </div>
          </div>}
          {(overview || tab === 'environments') && <Panel title="项目环境" extra={manage &&
            <Button aria-label="新增环境" icon={<PlusOutlined />} onClick={() => setEdit({ action: 'environment', title: '新增环境', name: '' })}>新增环境</Button>}>
            {!envs.length && <p className={s.muted}>暂无环境。添加环境后可关联资源并单独设置配置值。</p>}
            {visibleEnvs.map(e => <div className={s.row} key={e.id}>
              <div className={s.grow}><strong>{e.name}</strong><div className={s.muted}>环境修订 {e.revision}</div></div>
              {e.id === env ? <Status>当前环境</Status> : <Button onClick={() => switchTo(tab, e.id)}>选择环境</Button>}
              {manage && <Button onClick={() => setEdit({ action: 'environment', title: '编辑环境', name: e.name, env: e })}>编辑环境</Button>}
            </div>)}
            {visibleEnvs.length < envs.length && <Button onClick={() => switchTo('environments')}>查看全部环境</Button>}
          </Panel>}
          {overview && DeliverySummary && <DeliverySummary client={client} projectId={current.id} environment={env} />}
          {overview && <Panel title="资源引用" extra={<Button onClick={() => switchTo('resources')}>查看关联资源</Button>}>
            {refs.slice(0, 3).map(r => <div key={r.id} className={s.row}>{r.resource.name} · {r.entry}</div>)}
            {!refs.length && <span className={s.muted}>暂无可见的资源引用</span>}
          </Panel>}
          {tab === 'resources' && <Resources key={JSON.stringify([env, params.get('create')])} client={client} account={props.account} detail={detail}
            env={env} changeEnvironment={v => switchTo(tab, v, true)} canLink={allowed('projects.link')} saved={changed} />}
          {tab === 'settings' && <div className={s.stack}>
            <div className={s.note}>普通配置按环境、项目、空间的顺序继承。请将密码和令牌存入凭据库。</div>
            <Values key={env} account={props.account} client={client} scope={{ projectId: current.id, environment: env }}
              label={current.name + ' / ' + (environment?.name ?? '项目默认')} />
          </div>}
          {(tab === 'delivery' || tab === 'containers') && environment && <div className={s.note}>
            当前查看「{current.name}」的整个项目。来源环境为「{environment.name}」，实际操作以选定的主机和目标为准。
          </div>}
          {tab === 'delivery' && Delivery && <Delivery key={env} {...props} project={current} embedded />}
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
