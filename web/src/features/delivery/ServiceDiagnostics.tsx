import { lazy, Suspense, useState } from 'react'
import { Button, Input, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget, Project, ProjectService, ProjectDetail } from '../../api/generated'
import { LoadState } from '../../ui'
import AddressShortcut, { safeLink, type Readings } from './AddressShortcut'
import s from '../../patterns/Fields.module.css'

const AddressProbe = import.meta.env.MODE === 'complete' ? lazy(() => import('./AddressProbe')) : undefined
const ServiceVersionChecks = lazy(() => import('./ServiceVersionChecks'))

type Props = {
  client: Client
  project: Project
  service: ProjectService
  targets: DeployTarget[]
  detail: ProjectDetail
  environment?: string
  canCreate: boolean
  canMonitor: boolean
  refresh: () => void
  canDeploy?: boolean
  canExecute?: boolean
}

export function ProjectAccessLinks({ services, projectNames, readings }: {
  services: ProjectService[]
  readings?: Readings
  projectNames?: ReadonlyMap<string, string>
}) {
  const [term, search] = useState('')
  const entries = services.flatMap(v => v.remove ? [] : (v.addresses ?? []).filter(a => safeLink(a.url)).map(a => ({
    id: [v.projectId, v.service, a.url].join('/'), project: projectNames?.get(v.projectId) || v.projectId,
    service: v.service, ...a, serviceName: v.name,
  })))
  const visible = entries.filter(v => [v.project, v.name, v.serviceName, v.service, v.url].some(value =>
    value.toLowerCase().includes(term.trim().toLowerCase())))
  return <div className={s.stack}>
    <Input allowClear aria-label="筛选服务地址" placeholder="按项目、服务、名称或地址筛选" value={term} onChange={e => search(e.target.value)} />
    {!visible.length && <div className={s.muted}>{entries.length ? '没有匹配的访问地址。' : '暂无可访问的服务地址。'}</div>}
    {visible.map(v => <div key={v.id} className={s.row}>
      <div className={s.grow}>
        <div className={s.wrap}>{v.project} · {v.serviceName} <Tag>{v.service}</Tag></div>
        <AddressShortcut item={v} readings={readings} />
        <div className={s.code}>{v.url}</div>
      </div>
    </div>)}
  </div>
}

export default function ServiceDiagnostics({ client, project, service, targets, detail, environment, canCreate, canMonitor, refresh, canDeploy = false, canExecute = false }: Props) {
  const [view, open] = useState<'probe' | 'versions'>()
  if (service.projectId !== project.id) return null
  const instances = targets.filter(t => t.projectId === project.id && t.service === service.service)
  return <>
    {AddressProbe && canMonitor && !!service.addresses?.length && <Button onClick={() => open('probe')}>地址探测</Button>}
    {!!instances.length && <Button onClick={() => open('versions')}>实机版本核对</Button>}
    {AddressProbe && canMonitor && view === 'probe' && <Suspense fallback={<LoadState state="loading" />}>
      <AddressProbe key={service.service + '/' + service.revision} client={client} service={service}
        project={project} canCreate={canCreate} close={() => { open(undefined); refresh() }} />
    </Suspense>}
    {view === 'versions' && <Suspense fallback={<LoadState state="loading" />}>
      <ServiceVersionChecks key={[project.id, service.service, service.revision, environment].join('/')}
        client={client} detail={detail} service={service} targets={instances} environment={environment}
        canDeploy={canDeploy} canExecute={canExecute} close={() => open(undefined)} />
    </Suspense>}
  </>
}
