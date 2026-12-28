import { lazy, Suspense, useState } from 'react'
import { Alert, Button, Input, Modal, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget, Project, ProjectService, ServiceVersionResult } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

const AddressProbe = import.meta.env.MODE === 'complete' ? lazy(() => import('./AddressProbe')) : undefined
const date = (at: number) => at ? new Date(at).toLocaleString() : '暂无记录'

type Props = {
  client: Client
  project: Project
  service: ProjectService
  targets: DeployTarget[]
  canCreate: boolean
  canMonitor: boolean
  canDeploy?: boolean
  canExecute?: boolean
}

function safeLink(value: string) {
  const url = URL.parse(value)
  return url && !url.username && !url.password && ['https:', 'http:'].includes(url.protocol)
}

export function ProjectAccessLinks({ services, projectNames }: {
  services: ProjectService[]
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
        <a className={s.wrap} href={v.url} target="_blank" rel="noopener noreferrer">{v.name} ↗</a>
        <div className={s.code}>{v.url}</div>
      </div>
    </div>)}
  </div>
}

const states: Record<string, string> = {
  empty: '暂无已激活版本', untracked: '未找到本实例的激活记录', missing: '实机未找到已发布版本',
  match: '与上次激活版本一致', different: '与上次激活版本不一致',
}

function VersionCheck({ client, target, allowed }: { client: Client; target: DeployTarget; allowed: boolean }) {
  const [results, show] = useState<ServiceVersionResult[]>([])
  const { run, busy, error } = useAction()
  const latest = results[0]
  return <div className={s.row}>
    <div className={s.grow}>
      <div className={s.actions}>
        <strong>{target.name}</strong>
        <Tag>{target.stage === 'production' ? '生产' : '测试'}</Tag>
        <Button disabled={!allowed || busy} loading={busy} onClick={() => void run(async () => {
          const row = await client.call('serviceVersionCheck', { projectId: target.projectId, targetId: target.id, revision: target.revision })
          show(before => [row, ...before].slice(0, 10))
        })}>核对实机版本</Button>
      </div>
      <div className={s.code}>{target.path}</div>
      {!allowed && <div className={s.muted}>需要本项目的{target.stage === 'production' ? '生产执行' : '测试部署'}权限。</div>}
      {error && <Alert type="error" title={error} description="请核对服务器授权和连接，部署期间需等待完成后重试。" />}
      {latest && <>
        <div className={s.wrap}>
          <Tag color={latest.state === 'match' ? 'green' : 'orange'}>{states[latest.state]}</Tag>
          {latest.platform} · {date(latest.checkedAt)}
        </div>
        {latest.expected && <div className={s.wrap}>
          预期版本 <CopyableID value={latest.expected.slot} label="复制预期版本编号" />
          <div>发布产物 <CopyableID value={latest.artifactId || ''} label="复制已发布产物编号" /> · {date(latest.deployedAt ?? 0)}</div>
          <div>发布时{latest.healthy ? '健康检查通过' : '未确认健康'}，当前可用性请查看地址探测。</div>
          <div className={s.code}>{latest.expected.digest}</div>
        </div>}
        {latest.actual && <div className={s.wrap}>实机版本 <CopyableID value={latest.actual.slot} label="复制实机版本编号" />
          <div className={s.code}>{latest.actual.digest}</div></div>}
        {results.length > 1 && <details>
          <summary>本次打开期间的核对记录</summary>
          {results.slice(1).map((r, i) => <div key={i}>{date(r.checkedAt)} · {states[r.state]}</div>)}
        </details>}
      </>}
    </div>
  </div>
}

export default function ServiceDiagnostics({ client, project, service, targets, canCreate, canMonitor, canDeploy = false, canExecute = false }: Props) {
  const [view, open] = useState<'probe' | 'versions'>()
  if (service.projectId !== project.id) return null
  const instances = targets.filter(t => t.projectId === project.id && t.service === service.service)
  return <>
    {AddressProbe && canMonitor && !!service.addresses?.length && <Button onClick={() => open('probe')}>地址探测</Button>}
    {!!instances.length && <Button onClick={() => open('versions')}>实机版本核对</Button>}
    {AddressProbe && canMonitor && view === 'probe' && <Suspense fallback={<LoadState state="loading" />}>
      <AddressProbe key={service.service + '/' + service.revision} client={client} service={service}
        project={project} canCreate={canCreate} close={() => open(undefined)} />
    </Suspense>}
    {view === 'versions' && <Modal open width={680} title={service.name + ' · 实机版本核对'} onCancel={() => open(undefined)} footer={null}>
      <div className={s.stack}>
        <div className={s.note}>通过已绑定的 SSH 身份读取部署目录当前版本，核对已激活的产物摘要。不会运行发布脚本、重启服务或修改版本。</div>
        {instances.map(target => <VersionCheck key={target.id + '/' + target.revision} client={client} target={target}
          allowed={target.stage === 'production' ? canExecute : canDeploy} />)}
      </div>
    </Modal>}
  </>
}
