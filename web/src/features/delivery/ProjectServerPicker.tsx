import { useEffect, useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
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
import type { ServerAssignment } from './useProjectMachine'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; project: Project; onBound: (selection: ServerAssignment) => void }

export default function ProjectServerPicker(props: Props) {
  const [opened, open] = useState(false)
  return <>
    <Button onClick={() => open(true)}>选择服务器</Button>
    <PageLink to="servers" label="服务器管理" newTab />
    {opened && <Modal open destroyOnHidden width={720} title="选择项目使用的服务器" footer={null} onCancel={() => open(false)}>
      <Picker key={props.project.id} {...props} onBound={selection => { open(false); props.onBound(selection) }} />
    </Modal>}
  </>
}

function Picker({ client, project, onBound }: Props) {
  const { params } = useNavigation()
  const id = project.id
  const account = useRead(client, 'me')
  const access = useRead(client, 'capabilities')
  const detail = useQuery(client, 'projectDetail', { id })
  const canRead = !!account.data && has(account.data, 'nodes.read')
  const nodes = useRead(client, 'serverList', canRead)
  const ssh = useRead(client, 'sshStatuses', canRead && !!account.data && has(account.data, 'ssh.read'))
  const [environment, selectEnvironment] = useState(params.get('project') === id && params.getAll('environment').length === 1
    ? params.get('environment') : null)
  const [creating, create] = useState(false)
  const [name, edit] = useState('')
  const [target, choose] = useState('')
  const [review, confirm] = useState<Review>()
  const [notice, notify] = useState('')
  const [created, waitForEnvironment] = useState<{ name: string; revision: number; before: string[] }>()
  // Use the same response to select and render the new environment. Reporting
  // success before a second fetch made the ready server control disappear.
  useEffect(() => {
    if (!created || !detail.data) return
    const added = detail.data.project.revision === created.revision && detail.data.environments.find(e =>
      e.name === created.name && !created.before.includes(e.id))
    selectEnvironment(added ? added.id : '')
    notify(added ? '已创建环境「' + created.name + '」。' : '项目已变化，请重新选择服务器所属环境。')
    waitForEnvironment(undefined)
  }, [created, detail.data])
  const { busy, run, error, clear } = useAction()
  useDraft(!!name || busy)

  // SSH setup has its own credential and fingerprint workflow. Keep this
  // project's draft open while that workflow runs in a separate tab.
  const reloadNodes = nodes.reload
  const reloadSSH = ssh.reload
  const reloadAccess = access.reload
  useEffect(() => {
    if (review || busy) return
    const refresh = () => { void reloadNodes(); void reloadSSH(); void reloadAccess() }
    window.addEventListener('focus', refresh)
    return () => window.removeEventListener('focus', refresh)
  }, [review, busy, reloadNodes, reloadSSH, reloadAccess])

  function refresh() {
    clear()
    detail.reload()
    void account.reload()
    void reloadNodes()
    void reloadSSH()
    void reloadAccess()
  }
  const failure = detail.error || access.error || account.error || nodes.error
  if (failure) return <Alert type="error" title={created ? '环境已保存，刷新列表失败。请重新读取，无需再次创建。' : failure} action={<Button onClick={refresh}>重新读取</Button>} />
  if (created || !detail.data || !account.data || !access.data || canRead && !nodes.data) return <LoadState state="loading" />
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
      const saved = await client.call('projectApply', { change: { action: 'environment', projectId: id, revision: current.revision, name: value }, token: '' })
      edit('')
      create(false)
      waitForEnvironment({ name: value, revision: saved.revision, before: environments.map(v => v.id) })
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
  return <section className={s.stack} aria-label="关联项目服务器">
    <div className={s.actions}>
      <PageLink to="servers" label="前往服务器管理" newTab />
      <Button disabled={busy} onClick={refresh}>刷新服务器</Button>
    </div>
    {notice && <div role="status" className={s.muted}>{notice}</div>}
    {!env && environment && !creating && <Alert type="warning" title="原环境已不可用，请重新选择。" />}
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
      <div className={s.field}>服务器
        {hosts.length ? <Select aria-label="选择服务器" placeholder="搜索名称、地址或编号前缀" value={server?.id} disabled={busy}
          showSearch={{ optionFilterProp: 'label' }} onChange={v => { clear(); notify(''); choose(v) }}
          options={hosts.map(n => ({ value: n.id, label: [n.name, n.endpoints.find(e => e.transport === 'ssh')?.host, n.id.slice(0, 6)].filter(Boolean).join(' · ') }))} /> :
          <span className={s.muted}>{canRead ? '尚无可见的服务器，请登记服务器或申请查看权限。' : '请申请服务器读取权限。'}</span>}
      </div>
    </div>
    {server && <div className={s.actions}>
      <span className={s.grow}>SSH · {connection ? states[connection.probeStatus || connection.state] ?? connection.state :
        ssh.error || (ssh.data || !has(account.data, 'ssh.read') ? '请核对 SSH 查看权限' : '正在读取接入状态')}
        {connection?.state === 'unconfigured' && '。请先补齐 SSH 地址、连接凭据并核验主机指纹。'}
      </span>
      <PageLink to="servers" params={{ server: target, tab: 'ssh' }} label="前往 SSH 接入" newTab />
      <PageLink to="servers" params={{ server: target, tab: 'delivery' }} label="查看服务器用途" newTab />
    </div>}
    {server && !catalog.has(target) ? <span className={s.problem}>需要此服务器的目录摘要读取权限。</span> :
      ready ? <span className={s.muted}>这台服务器已关联，可继续配置构建或部署用途。</span> :
      conflict && env ? <div className={s.actions}>
        <span className={s.muted}>已有引用暂不可用于交付，请核对节点修订、目录摘要和项目自动化授权。</span>
        <PageLink to="projects" params={{ project: id, tab: 'resources', environment: env.id }} label="查看已有引用" newTab />
      </div> : <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!env || !server} onClick={associate}>关联服务器</Button>
        <span className={s.muted}>关联只对所选项目环境生效，不会更改服务器配置。</span>
      </div>}
    {review && <ProjectReview client={client} project={current} review={review}
      close={() => confirm(undefined)} saved={() => {
        const { target, targetRevision, environment } = review.change
        confirm(undefined)
        if (target && targetRevision && environment) onBound({ target, targetRevision, environment })
        else refresh()
      }} />}
  </section>
}
