import { lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { Project, ProjectChange } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { LoadState } from '../../ui'
import { has } from '../inventory/labels'
import ProjectReview, { type Review } from '../projects/ProjectReview'
import { states } from '../ssh/Progress'
import s from '../../patterns/Fields.module.css'

const RegisterNode = lazy(() => import('../inventory/RegisterNode'))
type Props = { client: Client; project: Project; onBound: () => void }

export default function ProjectServerPicker(props: Props) {
  return <Picker key={props.project.id} {...props} />
}

function Picker({ client, project, onBound }: Props) {
  const { params } = useNavigation()
  const id = project.id
  const account = useRead(client, 'me')
  const access = useRead(client, 'capabilities')
  const detail = useQuery(client, 'projectDetail', { id })
  const canRead = !!account.data && has(account.data, 'nodes.read')
  const nodes = useRead(client, 'nodeList', canRead)
  const ssh = useRead(client, 'sshStatuses', canRead && !!account.data && has(account.data, 'ssh.read'))
  const [environment, selectEnvironment] = useState(params.get('project') === id && params.getAll('environment').length === 1
    ? params.get('environment') : null)
  const [creating, create] = useState(false)
  const [name, edit] = useState('')
  const [registering, register] = useState(false)
  const [target, choose] = useState('')
  const [review, confirm] = useState<Review>()
  const [notice, notify] = useState('')
  const { busy, run, error, clear } = useAction()
  useDraft(!!name || busy)

  // SSH setup has its own credential and fingerprint workflow. Keep this
  // project's draft open while that workflow runs in a separate tab.
  const reloadNodes = nodes.reload
  const reloadSSH = ssh.reload
  const reloadAccess = access.reload
  useEffect(() => {
    if (!target || registering || review || busy) return
    const refresh = () => { void reloadNodes(); void reloadSSH(); void reloadAccess() }
    window.addEventListener('focus', refresh)
    return () => window.removeEventListener('focus', refresh)
  }, [target, registering, review, busy, reloadNodes, reloadSSH, reloadAccess])

  function refresh() {
    clear()
    detail.reload()
    void account.reload()
    void reloadNodes()
    void reloadSSH()
    void reloadAccess()
  }
  const failure = detail.error || access.error || account.error || nodes.error
  if (failure) return <Alert type="error" title={failure} action={<Button onClick={refresh}>重新读取</Button>} />
  if (!detail.data || !account.data || !access.data || canRead && !nodes.data) return <LoadState state="loading" />
  const { project: current, environments, references } = detail.data
  const permissions = access.data.objects.find(o => o.module === 'projects' && o.id === id)?.actions ?? []
  const canManage = permissions.includes('projects.manage')
  if (!permissions.includes('projects.link')) return <span className={s.muted}>关联服务器需要本项目的资源引用管理权限。</span>
  const catalog = new Set(access.data.objects.filter(o => o.module === 'catalog' && o.actions.includes('catalog.read')).map(o => o.id))
  const hosts = nodes.data?.filter(n => n.kind === 'server' && !n.retired) ?? []
  const server = hosts.find(n => n.id === target)
  const connection = ssh.data?.find(c => c.nodeId === target && c.nodeRevision === server?.revision)
  const environmentDraft = creating || !environments.length
  const env = environmentDraft ? undefined : environment === null && environments.length === 1
    ? environments[0] : environments.find(e => e.id === environment)
  const existing = references.filter(r => r.resource.id === target && r.environment === env?.id)
  // The backend derives AUTOMATE from current reference grants. Never grant
  // a new purpose or replace an existing reference from this form.
  const ready = existing.some(r => r.fields.includes('summary') && r.purposes.includes('AUTOMATE'))
  const conflict = existing.some(r => r.entry === 'delivery' || r.fields.includes('summary'))
  const duplicate = environments.some(e => e.name === name.trim())

  function addEnvironment() {
    if (!name.trim() || duplicate || !canManage) return
    void run(async () => {
      const value = name.trim()
      await client.call('projectApply', { change: { action: 'environment', projectId: id, revision: current.revision, name: value }, token: '' })
      notify('已创建环境「' + value + '」。')
      edit('')
      create(false)
      const latest = await client.call('projectDetail', { id })
      selectEnvironment(latest.environments.find(e => e.name === value)?.id ?? '')
      detail.reload()
    })
  }
  function associate() {
    if (!env || !server || conflict || !catalog.has(server.id)) return
    const change: ProjectChange = {
      action: 'link', projectId: id, revision: current.revision, environment: env.id, environmentRevision: env.revision,
      target: server.id, targetRevision: server.revision, entry: 'delivery', fields: ['summary'],
    }
    void run(async () => confirm({ change, impact: await client.call('projectPreview', change) }))
  }
  if (registering) return <Suspense fallback={<LoadState state="loading" />}>
    <RegisterNode account={account.data} client={client} intake={{ kind: 'server' }}
      close={reload => { register(false); if (reload) refresh() }}
      saved={(node, more) => {
        choose(node.id)
        notify('已登记「' + node.name + '」。请核对 SSH 接入后关联项目。')
        if (!more) register(false)
        void reloadNodes()
        void reloadSSH()
        void reloadAccess()
      }} />
  </Suspense>
  return <section className={s.stack} aria-label="关联项目服务器">
    <div className={s.actions}>
      <strong className={s.grow}>关联项目服务器</strong>
      {has(account.data, 'nodes.create') && <Button disabled={busy} onClick={() => register(true)}>登记新服务器</Button>}
      <Button disabled={busy} onClick={refresh}>刷新服务器</Button>
    </div>
    {notice && <div role="status" className={s.muted}>{notice}</div>}
    {error && <Alert type="error" title={error} action={<Button onClick={refresh}>刷新后核对</Button>} />}
    <div className={s.fields}>
      <div className={s.field}>项目环境
        {environmentDraft ? canManage ? <div className={s.actions}>
          <Input className={s.grow} aria-label="新环境名称" placeholder="例如 测试环境" maxLength={100}
            value={name} disabled={busy} onChange={e => { clear(); edit(e.target.value) }} />
          <Button disabled={!name.trim() || duplicate} loading={busy} onClick={addEnvironment}>创建环境</Button>
          {!!environments.length && <Button disabled={busy} onClick={() => { edit(''); create(false) }}>选择已有</Button>}
          {duplicate && <span className={s.problem}>该环境已存在，请直接选择。</span>}
        </div> : <span className={s.muted}>请项目管理员添加环境。</span> : <div className={s.actions}>
          <Select className={s.grow} aria-label="服务器所属环境" placeholder="选择项目环境" disabled={busy} value={env?.id}
            options={environments.map(e => ({ value: e.id, label: e.name }))} onChange={v => { clear(); selectEnvironment(v) }} />
          {canManage && <Button disabled={busy} onClick={() => create(true)}>新建环境</Button>}
        </div>}
      </div>
      <div className={s.field}>服务器节点
        {hosts.length ? <Select aria-label="选择服务器节点" placeholder="搜索服务器名称或编号" value={server?.id} disabled={busy}
          showSearch={{ optionFilterProp: 'label' }} onChange={v => { clear(); notify(''); choose(v) }}
          options={hosts.map(n => ({ value: n.id, label: n.name + ' · ' + n.id }))} /> :
          <span className={s.muted}>{canRead ? '尚无可见的服务器，请登记服务器或申请查看权限。' : '请申请服务器节点读取权限。'}</span>}
      </div>
    </div>
    {server && <div className={s.actions}>
      <span className={s.grow}>SSH · {connection ? states[connection.probeStatus || connection.state] ?? connection.state :
        ssh.error || (ssh.data || !has(account.data, 'ssh.read') ? '请核对 SSH 查看权限' : '正在读取接入状态')}
        {connection?.state === 'unconfigured' && '。请先补齐 SSH 地址、连接凭据并核验主机指纹。'}
      </span>
      <PageLink to="nodes" params={{ node: target, connect: '1' }} label="配置并核验 SSH（新窗口）" newTab />
    </div>}
    {server && !catalog.has(target) ? <span className={s.problem}>需要此服务器的目录摘要读取权限。</span> :
      ready ? <span className={s.muted}>这台服务器已关联，可继续配置构建或部署用途。</span> :
      conflict && env ? <div className={s.actions}>
        <span className={s.muted}>已有引用暂不可用于交付，请核对节点修订、目录摘要和项目自动化授权。</span>
        <PageLink to="projects" params={{ project: id, tab: 'resources', environment: env.id }} label="查看已有引用" newTab />
      </div> : <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!env || !server} onClick={associate}>关联服务器</Button>
        <span className={s.muted}>关联目录摘要后，具有项目自动化权限的成员可用同一台服务器构建和部署。</span>
      </div>}
    {review && <ProjectReview client={client} project={current} review={review}
      close={() => confirm(undefined)} saved={() => { confirm(undefined); notify('服务器已关联。'); detail.reload(); onBound() }} />}
  </section>
}
