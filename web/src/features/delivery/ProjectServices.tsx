import { lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Modal, Popconfirm, Tag } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { DeployConfig, DeployTarget, Project, ProjectService } from '../../api/generated'
import { LoadState, Panel } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { Review } from '../../patterns/Review'
import ServiceEditor, { serviceTypes } from './ServiceEditor'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import RuntimeLogs from './RuntimeLogs'
import { serviceLocation } from './runtimeBinding'
import { ProjectLink } from './ProjectLink'
import ReleaseStatus from './ReleaseStatus'
import { machines } from './machines'
import ServiceTarget from './ServiceTarget'
import ExternalJobs from './ExternalJobs'
import ServiceDiagnostics, { ProjectAccessLinks } from './ServiceDiagnostics'
import AddressShortcut, { useReadings } from './AddressShortcut'
import ServiceFlows, { useServiceFlows } from './ServiceFlows'
import { projectScope } from '../projects/projectSections'
import ProjectServerPicker from './ProjectServerPicker'
import s from '../../patterns/Fields.module.css'
import css from './Delivery.module.css'

// The complete console is the only assembly combining project delivery and logs.
const withLogs = import.meta.env.MODE === 'complete'
const Timeline = import.meta.env.MODE === 'complete' ? lazy(() => import('./ServiceLogTimeline')) : undefined

export default function ProjectServices({ client, project, canCreateLogs, canCreateChecks, canReadChains, canCreateChains }: {
  client: Client; project: Project; canCreateLogs: boolean; canCreateChecks: boolean; canReadChains: boolean; canCreateChains: boolean
}) {
  const { params, replaceQuery, links } = useNavigation()
  const environment = params.get('environment') || undefined
  const list = useQuery(client, 'deployTargets', { id: project.id, releases: true, environment })
  const context = useQuery(client, 'projectDetail', { id: project.id })
  const [edit, set] = useState<ProjectService>()
  const [addresses, showAddresses] = useState(false)
  const [timeline, showTimeline] = useState<string>()
  const logs = useRead(client, 'logSources', withLogs && links.some(v=>v.id==='logs') && !!list.data?.targets.length)
  const permissions = useRead(client, 'capabilities')
  const protection = permissions.data?.objects.some(o => o.id === project.id && o.module === 'delivery' && o.actions.includes('delivery.protect'))
  const [configure, setup] = useState('')
  const following = logs.data?.items.some(v => v.projectId === project.id && v.follow && v.enabled)
  const refreshLogs = logs.reload
  useEffect(() => {
    if (!following) return
    const id = window.setInterval(() => {
      if (document.visibilityState === 'visible') void refreshLogs()
    }, 12000)
    return () => window.clearInterval(id)
  }, [following, refreshLogs])
  const canBind = withLogs && canCreateLogs && links.some(v=>v.id==='logs')
  const [binding, select] = useState<string | undefined>(() => params.get('project') === project.id && params.getAll('service').length === 1 ? params.get('service') || undefined : undefined)
  const [targetId, target] = useState('')
  const bind = (value?: string, id = '') => {
    target(id)
    select(value)
    if (!value && params.has('service')) replaceQuery(q => q.delete('service'))
  }
  const { busy, run, clear, error } = useAction()
  const [detaching, detach] = useState<DeployTarget>()
  const data = list.data, detail = context.data
  const focus = projectScope(params, project.id).focusService
  const canCreate = canCreateChains && permissions.data?.objects.some(o => o.module === 'projects' &&
    o.id === project.id && o.actions.includes('projects.manage'))
  const graphs = useServiceFlows(client, project.id, canReadChains ? data?.targets : undefined, environment, focus)
  const readings = useReadings(client, project.id, data?.services)
  function reload() { list.reload(); context.reload() }
  if (list.error || context.error) return <Alert type="error" title={list.error || context.error} action={<Button onClick={reload}>重试</Button>} />
  if (!data || !detail) return <LoadState state="loading" />
  const entries = new Map(data.services.map(v => [v.service, v]))
  for (const t of data.targets) if (!entries.has(t.service)) {
    entries.set(t.service, { projectId: project.id, name: t.name, service: t.service, revision: 0 })
  }
  const options = machines(detail)
  const releases = new Map(data.releases?.map(v => [v.targetId, v]))
  const selected = binding && data.canConfigure ? entries.get(binding) : undefined
  if (edit && data.canConfigure) return <ServiceEditor client={client} detail={detail} initial={edit} saved={() => {
    set(undefined); reload()
  }} close={() => set(undefined)} />
  const remove = (value: ProjectService) => run(async () => {
    await client.call('projectServiceApply', { ...value, remove:true })
    reload()
  })
  const disconnect = (t: DeployTarget) => run(async () => {
    const config:DeployConfig = { id:t.id, projectId:t.projectId, revision:t.revision, machine:t.machine, service:t.service, name:t.name, remove:true }
    const { token } = await client.call('targetReview', { config })
    await client.call('targetApply', { config,token })
    detach(undefined); reload()
  })
  return <div className={s.stack}>
    <Panel title="项目服务" extra={<div className={s.actions}>
      {!selected && data.services.some(v => v.addresses?.length) && <Button onClick={() => showAddresses(true)}>全部访问地址</Button>}
      {!selected && data.canConfigure && <ProjectServerPicker client={client} project={project} onBound={reload} />}
      {!selected && data.canConfigure && <Button type="primary" icon={<PlusOutlined />} onClick={() => {
        clear(); set({ projectId: project.id, name: '', service: '', revision: 0 })
      }}>登记服务</Button>}
    </div>}>
      {addresses && <Modal open width={710} title="服务访问地址" onCancel={() => showAddresses(false)} footer={null}>
        <ProjectAccessLinks services={data.services} readings={readings.matches} projectNames={new Map([[project.id,project.name]])} />
      </Modal>}
      {readings.error && <Alert type="warning" title="暂时无法读取探测状态" action={<Button onClick={readings.reload}>重试</Button>} />}
      {graphs.error && <Alert type="warning" title="暂时无法读取关联执行链" action={<Button onClick={graphs.reload}>重试</Button>} />}
      {focus && !selected && <div className={s.actions}>
        {entries.has(focus) ? <span>已定位到 {entries.get(focus)?.name}</span> : <span role="alert">此服务已移除或不可见。</span>}
        <Button size="small" onClick={() => replaceQuery(p => { p.delete('focusService'); p.delete('externalJob'); p.delete('versionTarget') })}>显示全部服务</Button>
      </div>}
      {!detaching && error && <Alert type="error" title={error} description="如有实例仍在使用，请先核对环境与运行状态。" />}
      {!edit && !entries.size && <p className={s.muted}>{data.canConfigure ?
        '先登记要部署的服务，例如管理前端或 API。服务器可以稍后绑定。' : '当前没有可见服务。请联系有部署目标配置权限的成员登记。'}</p>}
      {!selected && <div className={css.cards}>{[...entries.values()].filter(v => !focus || focus === v.service).map(v => {
        const link = { project: project.id, service: v.service }
        const all = data.targets.filter(t => t.service === v.service)
        const targets = all.filter(t => !environment || t.machine.environment === environment)
        const feeds = logs.data?.items.filter(source => source.follow && targets.some(t => serviceLocation(t, source))) ?? []
        return <article key={v.service} className={css.service} aria-label={v.name}>
          <div className={s.actions}><strong className={s.grow}>{v.name}</strong><Tag>{v.service}</Tag>
            <Tag color="blue">{serviceTypes[v.serviceType || 'API']}</Tag>
            {Timeline && !!feeds.length && <Button size="small" onClick={() => showTimeline(v.service)}>合并日志</Button>}
            {Timeline && timeline === v.service && !!feeds.length && <Suspense fallback={<span>正在加载…</span>}>
              <Timeline client={client} projectId={project.id} service={v.service} name={v.name} targets={targets}
                sources={feeds} close={() => showTimeline(undefined)} />
            </Suspense>}
          </div>
          {!!v.tags?.length && <div>{v.tags.map(tag => <Tag key={tag}>{tag}</Tag>)}</div>}
          {v.description && <div className={s.muted}>{v.description}</div>}
          {v.repositories?.map((r,i) => <div className={s.actions} key={r.alias}>
            <span>{i ? '依赖' : '主仓库'}</span><ProjectLink {...link} panel="repos" extra={{ repository:r.alias }} label={r.alias} />
            {r.path !== '.' && <code>{r.path}</code>}
          </div>)}
          {!!v.products?.length && <div className={s.actions}>关联产物
            {v.products.map(p => <ProjectLink key={p} {...link} panel="artifacts" extra={{ focusProduct: p }} label={p} />)}
          </div>}
          {!!v.addresses?.length && <div className={css.shortcuts}>{v.addresses.map(a =>
            <AddressShortcut key={a.url} item={a} readings={readings.matches} />)}</div>}
          {targets.map(t => {
            const release = releases.get(t.id)
            const located = (kind:string) => logs.data?.items.some(source => source.kind===kind && serviceLocation(t,source))
            return <div key={t.id} className={css.instance}>
            <div><Tag color={t.stage === 'production' ? 'orange' : 'green'}>{t.stage === 'production' ? '生产' : '测试'}</Tag>{t.name}</div>
            <div className={s.muted}>{options.find(o => o.value === t.machine.reference)?.label}</div>
            <code>{t.path}</code>
            {release?.revision === t.revision && <ReleaseStatus key={t.id} client={client} project={project.id} service={t.service} release={release} />}
            <ServiceFlows target={t} links={graphs.matches?.get(t.id)} />
            {withLogs && logs.data && <RuntimeLogs client={client} target={t} logs={logs.data} changed={logs.reload}
              canCreate={canBind} start={configure===t.id} close={()=>setup('')} />}
            <div className={s.actions}>
              {canReadChains && canCreate && <>
                <ProjectLink {...link} panel="chains" extra={{ targetId:t.id }} label="创建部署链" />
                <ProjectLink {...link} panel="chains" extra={{ targetId:t.id, recipe:'HISTORY_DEPLOY' }} label="用历史产物建链" />
              </>}
              <PageLink to="servers" params={{ server:t.machine.target }} label="查看服务器" newTab />
              {!located('journal') && <PageLink to="servers" params={{ server:t.machine.target, tab:'systemd' }} label="系统服务" newTab />}
              {!located('container') && links.some(v => v.id === 'containers') && <PageLink to="servers" params={{ server:t.machine.target, tab:'containers' }} label="容器" newTab />}
              {data.canConfigure && <>
                <Button onClick={() => bind(v.service, t.id)}>修改实例</Button>
                <Button type="text" danger onClick={() => { clear(); detach(t) }}>解绑实例</Button>
              </>}
            </div>
          </div>})}
          {!targets.length && <span className={s.muted}>{all.length ? '此环境没有绑定实例' : '尚未绑定服务器'}</span>}
          <div className={s.actions}>
            {data.canConfigure && <Button onClick={() => bind(v.service)}>绑定服务器</Button>}
            <ServiceDiagnostics client={client} project={project} service={v} targets={all} detail={detail} environment={environment} canCreate={canCreateChecks} refresh={readings.reload}
              canMonitor={links.some(link => link.id === 'services')} canDeploy={data.canDeploy} canExecute={data.canExecute} />
            {!!v.revision && <ExternalJobs client={client} service={v} canManage={data.canConfigure} />}
            {protection && !!v.revision && <ProjectLink {...link} panel="protection" label="数据保护" extra={{ service:v.service }} />}
            {data.canConfigure && <Button onClick={() => { clear(); set(v) }}>{v.revision ? '编辑服务' : '补全登记'}</Button>}
            {data.canConfigure && !!v.revision && <Popconfirm title={'移除服务「' + v.name + '」？'}
              description="关联的外部作业将停用，回执凭据将撤销。执行图历史和远端文件保留。" okText="确认移除" cancelText="取消"
              onConfirm={() => remove(v)} disabled={!!all.length || busy}>
              <Button type="text" danger disabled={!!all.length || busy} title={all.length ? '请先解绑所有环境的实例' : undefined}>移除服务</Button>
            </Popconfirm>}
          </div>
        </article>
      })}</div>}
    </Panel>
    {selected && <ServiceTarget key={selected.service + targetId} client={client} detail={detail} service={selected}
      before={data.targets.find(v => v.id === targetId && v.service === selected.service)}
      afterBind={canBind ? setup : undefined} refresh={reload} close={() => bind(undefined)} />}
    {detaching && <Review open title="解绑服务实例" action="确认解绑" confirm={() => void disconnect(detaching)}
      close={() => detach(undefined)} disabled={busy} error={error}>
      <strong>{detaching.name} · {options.find(v => v.value === detaching.machine.reference)?.label}</strong>
      <div>{detaching.path}</div>
      <p>引用此实例的执行图将不能继续向该实例部署。远端文件、服务器、日志和运行记录保留。</p>
    </Review>}
    {withLogs && logs.error && <Alert type="warning" title="暂时无法读取此项目的日志来源" action={<Button onClick={logs.reload}>重试</Button>} />}
  </div>
}
