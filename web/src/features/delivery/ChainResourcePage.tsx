import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget, Project, ProjectDetail, RepoPage, TargetPage } from '../../api/generated'
import { LoadState } from '../../ui'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { checkoutFailure } from './Capacity'
import { registeredLock, registeredTarget, type ServiceReceipt } from './chainResources'
import Repositories from './Repositories'
import ServiceEditor from './ServiceEditor'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; project: Project; cancel: () => void }
type AddRepository = { kind: 'repository'; deferred: boolean; saved: (page: RepoPage, lock?: string) => void }
type AddService = { kind: 'service'; saved: (page: TargetPage, target: DeployTarget) => void }
export type ResourceRequest = AddRepository | AddService

function RepositoryPage({ client, project, cancel, saved, deferred }: Props & AddRepository) {
  const [page, register] = useState<RepoPage>()
  const [invalid, block] = useState(false)
  const mounted = useRef(false)
  useLayoutEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  const action = useAction()
  if (!page) return <Repositories client={client} project={project} alias="" initial append={register} cancel={cancel} />
  const { set } = page
  const checkout = () => action.run(async () => {
    const projectId = project.id
    const lock = await client.call('repoLock', { projectId, revision: set.revision }).catch(checkoutFailure)
    const current = await client.call('repoHistory', { projectId, id: lock.id, offset: 0, forRun: true })
    const id = registeredLock(projectId, set, lock, current.items)
    if (!id) return block(true)
    if (mounted.current) saved(page, id)
  })
  return <div className={s.stack}>
    <Alert type="success" title={'仓库已保存 · 项目仓库修订 ' + set.revision}
      description="执行链使用整组仓库的锁定版本。其他节点或入口引用的旧版本需要重新选择。" />
    {set.items.map(r => <div key={r.alias} className={s.code}>{r.alias} · {r.origin} · {r.ref} → {r.directory}</div>)}
    {!page.canCheckout && <span>当前账号没有仓库检出权限，请在获得权限后选择提交。</span>}
    {action.error && <Alert type="warning" title={action.error} />}
    {invalid && <Alert type="warning" title="仓库修订或可用权限已变化，未选用此次提交。请返回后重新核对。" />}
    <div className={s.actions}>
      {page.canCheckout && !invalid && <Button type="primary" loading={action.busy} onClick={checkout}>拉取并选用提交</Button>}
      <Button disabled={action.busy} onClick={() => saved(page)}>{deferred ? '稍后选择提交' : '保留原输入，返回执行链'}</Button>
    </div>
  </div>
}

function ServicePage({ client, project, cancel, saved }: Props & AddService) {
  const [receipt, registered] = useState<ServiceReceipt>()
  const [updated, refresh] = useState<ProjectDetail>()
  const initial = useQuery(client, 'projectDetail', { id: project.id })
  const detail = updated ?? initial.data
  const action = useAction()
  const targets = useQuery(client, 'deployTargets', { id: project.id }, !!receipt)
  const page = targets.data
  const target = page && receipt && registeredTarget(project.id, receipt, page)
  const done = useRef(false)
  useEffect(() => {
    if (done.current || !page || !target) return
    done.current = true
    saved(page, target)
  }, [page, target, saved])
  if (receipt) {
    if (!targets.error && (!page || target)) return <span role="status">服务已保存，正在核对实例与授权…</span>
    return <Alert type="warning" title="服务已保存，实例或授权已变化，未回填。"
      description={targets.error || '请核对项目服务和服务器授权，再选择当前可用的实例。'}
      action={<div className={s.actions}><Button onClick={targets.reload}>重新核对</Button><Button onClick={cancel}>返回执行链</Button></div>} />
  }
  if (!detail) return <div className={s.stack}>
    {initial.error ? <Alert type="warning" title={initial.error} action={<Button onClick={initial.reload}>重试</Button>} /> : <LoadState state="loading" />}
    <Button onClick={cancel}>取消</Button>
  </div>
  return <>
    <div className={s.muted}>在当前项目登记服务和首个实例。保存后选用此实例，不会部署或启动服务。</div>
    {action.error && <Alert type="warning" title={action.error} />}
    <ServiceEditor client={client} initial={{ projectId: project.id, service: '', name: '', revision: 0 }} detail={detail}
      chain={{ busy: action.busy, failed: !!action.error, refresh: () => void action.run(async () => refresh(await client.call('projectDetail', { id: project.id }))) }}
      close={cancel} saved={(service, machine) => registered({ service, machine })} />
  </>
}

export default function ChainResourcePage({ request, ...props }: Props & { request: ResourceRequest }) {
  const heading = useRef<HTMLHeadingElement>(null)
  useLayoutEffect(() => {
    heading.current?.focus({ preventScroll: true })
    heading.current?.scrollIntoView({ block: 'start' })
  }, [])
  return <section className={s.stack}>
    <h3 ref={heading} tabIndex={-1}>{props.project.name} · {request.kind === 'repository' ? '构建来源' : '添加项目服务'}</h3>
    {request.kind === 'repository' ? <RepositoryPage {...props} {...request} /> : <ServicePage {...props} {...request} />}
  </section>
}
