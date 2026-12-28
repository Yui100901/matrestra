import { useEffect, useState } from 'react'
import { Alert, Button, Pagination, Popconfirm, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { Account, Project, ProtectionCopy, ProtectionJob } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { LoadState, Panel } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { requestLeave } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { has } from '../inventory/labels'
import { ProjectLink } from './ProjectLink'
import ProtectionEditor from './ProjectProtectionEditor'
import { machines } from './machines'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; project: Project; account: Account; service?: string }

const at = (n: number) => n ? new Date(n).toLocaleString() : '—'
const names: Record<string, string> = {
  capture: '采集', restore: '隔离恢复', backup: '备份', verify: '恢复演练', cleanup: '清理副本',
  queued: '排队中', running: '执行中', succeeded: '成功', success: '成功', failed: '失败',
  review: '需人工核对', deleted: '已清理', available: '可用', pending: '待处理',
}
const reasons: Record<string, string> = {
  stale: '授权或配置已变化，请核对服务器、服务及凭据后保存。',
  isolation: '主机或数据库集群未隔离，或演练角色权限不符合要求。',
  directory: '请检查备份目录归属、路径和权限，应为 SSH 用户独占的 0700 目录。',
  connection: '连接或授权不可用，请核对 SSH 信任、凭据和项目引用。',
  integrity: '归档大小或 SHA-256 校验失败，已停止操作。',
  version: '请核对 PostgreSQL 客户端与服务器主版本。',
  check: '恢复后的表或数据未通过只读检查。',
  cleanup: '演练库清理未确认，请在演练机核对临时数据库。',
  operation: '请核对数据库连接、客户端、文件路径、磁盘空间及 pg_control_system() 权限。',
  interrupted: '任务中断，未自动重试。请核对备份目录和临时库。',
  remote: '远端执行未确认，请核对 Linux 主机的 Python 3 和 PostgreSQL 客户端。',
}
const state = (value: string) => <Tag color={['success', 'succeeded', 'available'].includes(value) ? 'success'
  : value === 'failed' ? 'error' : value === 'review' ? 'warning' : 'default'}>{names[value] ?? value}</Tag>
const size = (n: number) => n < 1024 ? n + ' B' : n < 1048576 ? (n / 1024).toFixed(1) + ' KiB' : (n / 1048576).toFixed(1) + ' MiB'

function Volumes({ client, project }: { client: Client; project: Project }) {
  const { links } = useNavigation()
  const enabled = links.some(v => v.id === 'containers')
  const history = useQuery(client, 'containerList', { projectId: project.id, id: '', offset: 0 }, enabled)
  if (!enabled) return null
  const records = history.data?.items.filter(v => v.kind === 'capture' || v.kind === 'restore').slice(0, 5)
  return <Panel title="容器与命名卷" extra={<PageLink to="containers" label="采集或恢复容器" params={{ project: project.id }} />}>
    <p className={s.muted}>在容器管理中选择服务器和容器，停机采集配置、镜像和命名卷。打开成功记录可将加密包恢复到新主机。</p>
    {history.error && <Alert type="warning" title={history.error} action={<Button onClick={history.reload}>重试</Button>} />}
    {records && !records.length && <span className={s.muted}>最近的项目操作中暂无采集或恢复记录。</span>}
    {records?.map(v => <div className={s.row} key={v.id}>
      <strong>{names[v.kind]} · {v.name || v.originName}</strong>{state(v.state)}
      <span className={s.grow}>{at(v.createdAt)}{v.bytes > 0 && ' · ' + size(v.bytes)}</span>
      <PageLink to="containers" label="查看记录" params={{ project: project.id, operation: v.id }} />
    </div>)}
  </Panel>
}

export default function ProjectProtection({ client, project, service, account }: Props) {
  const { params, replaceQuery } = useNavigation()
  const enabled = has(account, 'delivery.protect')
  const focused = params.has('protectionJob')
  const list = useQuery(client, 'deployTargets', { id: project.id }, enabled && !focused)
  if (focused) {
    const jobId = params.get('protectionJob') ?? ''
    if (!enabled || !service || params.getAll('service').length !== 1 || params.getAll('project').length !== 1 ||
      params.get('project') !== project.id || params.getAll('protectionJob').length !== 1 || !/^[A-Z2-7]{26}$/.test(jobId)) {
      return <Alert type="warning" title="保护任务链接不明确或当前不可用。" />
    }
    return <ProtectionReceipt client={client} projectId={project.id} service={service} jobId={jobId} />
  }
  const services = list.data?.services ?? []
  const key = params.get('service') || service || services[0]?.service
  const selected = services.find(v => v.service === key)
  return <div className={s.stack}>
    <Panel title="PostgreSQL 数据保护" extra={<ProjectLink project={project.id} panel="services" label="管理项目服务" />}>
      {!enabled ? <Alert type="info" title="数据库保护需要项目的「维护项目数据库备份与隔离恢复演练」权限。" />
        : list.error ? <Alert type="error" title={list.error} action={<Button onClick={list.reload}>重试</Button>} />
        : !list.data ? <LoadState state="loading" />
        : !services.length ? <p className={s.muted}>先在项目中登记要保护的服务，再为其配置独立的备份目录和计划。</p>
        : <div className={s.actions}>
          <label className={s.grow}>保护的服务
            <Select aria-label="保护的服务" style={{ width: '100%' }} value={selected?.service} placeholder="请选择已登记服务"
              options={services.map(v => ({ value: v.service, label: v.name + ' · ' + v.service }))}
              onChange={value => requestLeave(() => replaceQuery(q => q.set('service', value)))} />
          </label>
          {!selected && <span className={s.problem}>指定服务不可用，请重新选择。</span>}
        </div>}
    </Panel>
    {selected && <Database key={project.id + '.' + selected.service} client={client} project={project} service={selected.service} />}
    <Volumes client={client} project={project} />
  </div>
}

function ProtectionReceipt({ client, projectId, service, jobId }: { client: Client; projectId: string; service: string; jobId: string }) {
  const query = useQuery(client, 'protectionPage', { projectId, service, copyOffset: 0, jobOffset: 0, jobId })
  const job = query.data?.jobs.find(v => v.id === jobId)
  return <Panel title={'数据保护任务 · ' + service} extra={<div className={s.actions}>
    <Button onClick={query.reload}>刷新记录</Button>
    <ProjectLink project={projectId} panel="protection" extra={{ service }} label="返回全部记录" />
  </div>}>
    {query.error ? <Alert type="warning" title={query.error} /> : !query.data ? <LoadState state="loading" /> :
      !job ? <Alert type="warning" title="指定任务不可见或已清理。" /> :
        <><div className={s.code}>任务编号 {job.id}</div><Job job={job} /></>}
  </Panel>
}

function Database({ client, project, service }: { client: Client; project: Project; service: string }) {
  const [editing, edit] = useState(false)
  const [copyOffset, copies] = useState(0)
  const [jobOffset, jobs] = useState(0)
  const [notice, message] = useState('')
  const { run, busy, clear, error } = useAction()
  const projectId = project.id
  const detail = useQuery(client, 'projectDetail', { id: projectId })
  const query = useQuery(client, 'protectionPage', { projectId, service, copyOffset, jobOffset })
  const data = query.data
  const config = data?.config
  const options = detail.data ? machines(detail.data) : []
  const host = (id: string) => options.find(v => v.use.target === id)?.label ?? id
  const running = data?.jobs.some(v => v.status === 'queued' || v.status === 'running')
  useEffect(() => {
    if (!running || editing) return
    const id = window.setTimeout(query.reload, 4000)
    return () => window.clearTimeout(id)
  }, [running, editing, query.reload])
  if (query.error) return <Alert type="error" title={query.error} action={<Button onClick={query.reload}>重试</Button>} />
  if (!data) return <LoadState state="loading" />
  if (editing) return <ProtectionEditor client={client} project={project} service={service} options={options}
    loading={!detail.data && !detail.error} error={detail.error} refresh={detail.reload} initial={config ?? undefined}
    done={saved => { edit(false); if (saved) { message('数据保护配置已保存'); query.reload() } }} />
  const configure = () => { clear(); message(''); edit(true) }
  if (!config) return <Panel title="设置异机备份">
    <p>从已关联的项目服务器选择源数据库和独立备份机。可添加第三台服务器，用新建的临时库验证副本。</p>
    <Button type="primary" onClick={configure}>配置数据保护</Button>
  </Panel>
  const disabled = busy || !!running
  const start = (kind: string, copyId?: string) => run(async () => {
    const job = await client.call('protectionStart', { projectId, service, revision: config.revision, kind, copyId, requestId: newRequestId() })
    message(names[job.kind] + '已提交 · ' + job.id)
    jobs(0); copies(0); query.reload()
  })
  const pin = (v: ProtectionCopy) => run(async () => {
    await client.call('protectionPin', { projectId, service, copyId: v.id, pinned: !v.pinned })
    message(v.pinned ? '已取消固定' : '已固定副本')
    query.reload()
  })
  return <>
    <Panel title="异机备份" extra={<div className={s.actions}>
      <Button disabled={disabled} onClick={configure}>编辑保护配置</Button>
      <Button disabled={disabled || data.stale} type="primary" onClick={() => start('backup')}>立即备份</Button>
    </div>}>
      <div className={s.stack}>
        {data.stale && <Alert type="warning" title="服务、服务器或授权有变化，请重新核对并保存配置。" />}
        {error ? <Alert type="error" title={error} action={<Button onClick={query.reload}>刷新</Button>} /> :
          notice && <Alert type="info" title={notice} closable onClose={() => message('')} />}
        <div className={s.fields}>
          <div className={s.note}><strong>源数据库</strong><div>{host(config.source.machine.target)}</div>{config.source.database} · {config.source.port}</div>
          <div className={s.note}><strong>副本目录</strong><div>{host(config.storage.target)}</div><code>{config.directory}</code></div>
          <div className={s.note}><strong>恢复演练</strong><div>{config.verify ? host(config.verify.machine.target) : '未设置演练机'}</div>
            {config.checkTable && <span>{config.checkSchema}.{config.checkTable} · {config.requireRows ? '要求有数据' : '检查表'}</span>}
          </div>
        </div>
        <div>{config.cron ? config.cron + ' · ' + config.timeZone + ' · 下次备份（本地时间）' + at(data.nextAt) : '仅手动备份'}
          <div className={s.muted}>保留 {config.retentionDays} 天 · {config.autoCleanup ? '自动清理' : '手动清理'} · 始终保留固定副本、最新副本和最近通过演练的副本。</div>
        </div>
      </div>
    </Panel>
    <Panel title={'备份副本 · ' + data.copyCount} extra={<Button onClick={query.reload}>刷新记录</Button>}>
      {!data.copies.length && <span className={s.muted}>尚无已完成的副本，点击「立即备份」创建第一份。</span>}
      {data.copies.map(v => <div key={v.id} className={s.row}>
        <div className={s.grow}>
          <strong>{v.database} · {size(v.size)}</strong> {state(v.status)}{v.pinned && <Tag color="blue">已固定</Tag>}
          <div>{at(v.createdAt)} · {host(v.storageId)}</div>
          <div className={s.code}>{v.path}</div>
          <details><summary>查看来源与校验值</summary>源服务器 · {host(v.sourceId)}<div className={s.code}>SHA-256 · {v.sha256}</div></details>
          <div className={s.muted}>{v.lastVerifiedAt ? '上次演练成功 · ' + at(v.lastVerifiedAt) : '尚无通过记录'}</div>
        </div>
        {v.status === 'available' && <div className={s.actions}>
          {v.pinned ? <Popconfirm title="取消固定后，过期副本可被清理。确认取消？" onConfirm={() => pin(v)}>
            <Button disabled={disabled}>取消固定</Button></Popconfirm> : <Button disabled={disabled} onClick={() => pin(v)}>固定副本</Button>}
          {config.verify && <Popconfirm title="在演练机创建临时空库并恢复？" description="校验结束后会核对并清理本次创建的数据库。"
            onConfirm={() => start('verify', v.id)}><Button disabled={disabled || data.stale}>恢复演练</Button></Popconfirm>}
          {v.removable && <Popconfirm title="永久清理这个过期副本？" description={v.path} onConfirm={() => start('cleanup', v.id)}>
            <Button disabled={disabled || data.stale} danger>清理副本</Button></Popconfirm>}
        </div>}
      </div>)}
      <Pages count={data.copyCount} offset={copyOffset} move={copies} />
    </Panel>
    <Panel title={'执行记录 · ' + data.jobCount}>
      {!data.jobs.length && <span className={s.muted}>尚无备份、恢复演练或清理记录。</span>}
      {data.jobs.map(job => <Job key={job.id} job={job} />)}
      <Pages count={data.jobCount} offset={jobOffset} move={jobs} />
    </Panel>
  </>
}

function Job({ job }: { job: ProtectionJob }) {
  return <div className={s.row}>
    <strong>{names[job.kind]}</strong>{state(job.status)}
    <div className={s.grow}>
      <div>{job.trigger === 'schedule' ? '计划' : '手动'} · {at(job.createdAt)}{job.finishedAt > 0 && ' → ' + at(job.finishedAt)}</div>
      <div className={s.code}>副本 · {job.copyId}</div>
      {job.verificationDb && <div className={s.code}>临时库 · {job.verificationDb}</div>}
      {job.reason && <div className={s.problem}>{reasons[job.reason] || '请核对远程执行环境。'}</div>}
    </div>
  </div>
}

function Pages({ count, offset, move }: { count: number; offset: number; move: (offset: number) => void }) {
  return count > 10 ? <Pagination size="small" simple hideOnSinglePage total={count} current={offset / 10 + 1} pageSize={10}
    showSizeChanger={false} onChange={n => move((n - 1) * 10)} /> : null
}
