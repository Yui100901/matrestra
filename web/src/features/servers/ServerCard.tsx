import { Button, Checkbox, Tag } from 'antd'
import { AgentStatus } from './NodeAgent'
import type { Device, NodeGroup, Server, SSHStatus, ServerUsage } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'
import css from './Servers.module.css'

const readings = { cpu: 'CPU', memory: '内存', disk: '磁盘' }
export type Sort = 'name' | keyof typeof readings | 'rootDisk' | 'rx' | 'tx'
export function sortValue(status: SSHStatus | undefined, sort: Sort) {
  if (!status || sort === 'name') return -1
  return (sort === 'rx' || sort === 'tx' || sort === 'rootDisk' ? status[sort] : status.usage?.[sort]) ?? -1
}
function speed(n?: number | null) {
  if (n == null) return '未知'
  const units = ['B/s', 'KiB/s', 'MiB/s', 'GiB/s', 'TiB/s']
  let i = 0
  while (n >= 1024 && i < units.length - 1) { i++; n /= 1024 }
  return n.toLocaleString('zh-CN', { maximumFractionDigits: 1 }) + ' ' + units[i]
}
const monitor: Record<string, string> = {
  manual: '仅手动采集', paused: '采集已暂停', suspended: '空间定时采集已暂停', waiting: '等待采样', running: '正在采集',
  failed: '采集失败', stale: '采样已过期', partial: '部分读数缺失', ready: '定时采集正常',
}
export function Usage({ usage }: { usage: ServerUsage }) {
  return <div className={css.usage}>{(Object.keys(readings) as (keyof typeof readings)[]).map(k => {
    const value = usage[k]
    return <div key={k} title={k === 'disk' ? '占用率最高的挂载点' : readings[k] + ' 使用率'}>
      <span>{readings[k]}</span><b>{value == null ? '未采集' : value.toFixed(1) + '%'}</b>
      {value != null && <progress aria-label={readings[k] + ' 使用率'} value={value} max={100} className={value >= 85 ? css.busy : ''} />}
    </div>
  })}</div>
}
const labels: Record<string, string> = {
  unconfigured: '未配置 SSH', unverified: '待观测', pending: '待核验', trusted: '已核验',
  connected: '上次测试通过', changed: '指纹变化', unreachable: '无法连通', authentication_failed: '认证失败',
  stale: '需重新配置', credential_expired: '凭据失效',
}
export function Access({ status }: { status?: SSHStatus }) {
  if (!status) return null
  const key = status.state === 'trusted' && status.probeStatus || status.state
  return <Tag className={css.tag} color={key === 'connected' ? 'green' : key === 'trusted' ? 'blue' : key === 'unconfigured' ? 'default' : 'orange'}>
    {labels[key] ?? '需检查接入'}
  </Tag>
}
export function addresses(server: Server) {
  return server.endpoints.filter(e => e.transport === 'ssh').map(e =>
    (e.host.includes(':') ? '[' + e.host + ']' : e.host) + ':' + e.port).join(' · ')
}

export type ServerItem = {
  server: Server; agent?: Device; now: number; status?: SSHStatus; groups: NodeGroup[]; selectable: boolean; selected: boolean; operate: boolean
  toggle: (on: boolean) => void; manage: boolean; edit: () => void; test: () => void
}
export function ConnectionActions({ server, status, test }: Pick<ServerItem, 'server' | 'status' | 'test'>) {
  if (!status) return null
  const history = status.state === 'trusted' && !!status.probedAt
  return <>
    {!!status.probeRevision && <Button onClick={test}>测试连接</Button>}
    <PageLink to="servers" params={{ server: server.id, tab: 'ssh', ...(history && { history:'probes' }) }}
      label={['pending','changed'].includes(status.state) ? '核验指纹' : history ? '测试记录' : 'SSH 接入'} />
  </>
}

export default function ServerCard({ server, agent, now, status, groups, selectable, selected, operate, toggle, manage, edit, test }: ServerItem) {
  const { navigate } = useNavigation()
  const open = () => navigate('/console/servers?' + new URLSearchParams({ server: server.id }))
  return <article className={css.card} aria-label={server.name} data-selected={selected} data-list-row={server.id}
    onClick={e => {
      if (!(e.target as Element).closest('button, a, label, input, progress') && !window.getSelection()?.toString()) open()
    }}>
    <div className={css.title}>
      {selectable && <Checkbox aria-label={'选择 ' + server.name} checked={selected} onChange={e => toggle(e.target.checked)} />}
      <button className={css.name} onClick={open}>{server.name}</button>
      <Access status={status} />
    </div>
    <div className={css.endpoint}>{status?.login && status.address ? status.login + '@' + status.address : addresses(server) || '尚未登记地址'}</div>
    {agent && <div className={css.actions}><AgentStatus device={agent} now={now} />
      <PageLink to="servers" params={{ server:server.id, tab:'agent' }} label="代理接入" /></div>}
    {(!!groups.length || !!server.profile.tags.length) && <div className={css.actions}>
      {groups.map(g => <Tag color="cyan" className={css.tag} key={g.id}>{g.name}</Tag>)}
      {server.profile.tags.map(t => <Tag className={css.tag} key={t}>{t}</Tag>)}
    </div>}
    {server.profile.description && <span className={css.info}>{server.profile.description}</span>}
    {status?.usage && <Usage usage={status.usage} />}
    {(status?.rootDisk != null || status?.interface) && <div className={css.actions}>
      {status.rootDisk != null && <span>根盘 {status.rootDisk.toFixed(1)}%</span>}
      {status.interface && <span>{status.interface} ↓ {speed(status.rx)} ↑ {speed(status.tx)}</span>}
    </div>}
    {status?.monitor && <div className={css.actions}>
      <Tag color={['paused', 'failed', 'stale'].includes(status.monitor) ? 'orange' : 'default'}>{monitor[status.monitor]}</Tag>
      <PageLink to="servers" params={{ server: server.id, tab: 'metrics' }} label="查看趋势" />
    </div>}
    {(status?.collection?.sampledAt || status?.probedAt) ? <span className={s.muted}>
      {status.collection?.sampledAt ? '资源采样' : '连接测试'} · {new Date(status.collection?.sampledAt || status.probedAt!).toLocaleString()}
      {(!status.monitor || status.monitor === 'manual') && !!status.collection?.expiresAt && status.collection.expiresAt < Date.now() && ' · 已过期'}
    </span> : null}
    <footer className={css.actions}>
      <Button type="primary" onClick={open}>查看详情</Button>
      <ConnectionActions server={server} status={status} test={test} />
      {operate && status?.state === 'trusted' && <PageLink to="servers" params={{ server: server.id, tab: 'ops' }} label="运行命令" />}
      {manage && <Button type="text" onClick={edit}>编辑</Button>}
    </footer>
  </article>
}
