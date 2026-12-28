import { useMemo, useState } from 'react'
import { Button, Input, Select, Tag } from 'antd'
import type { ContainerItem } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { Code, stamp, status } from './Common'
import { type Host, type Scan, resources, size } from './fleet'
import s from '../../patterns/Fields.module.css'

type Props = {
  scans: Scan[]
  retry: (servers: Host[]) => void
}

const unavailable: Record<string, string> = { version: '引擎版本', networks: '网络', usage: '磁盘占用与引用' }
function unhealthy(c: ContainerItem) {
  return c.health === 'unhealthy' || ['dead', 'restarting'].includes(c.state) || c.state === 'exited' && c.exitCode !== 0
}

function Health({ v, retry }: { v: Scan; retry: () => void }) {
  const { server, data } = v
  const count = data?.containers.filter(unhealthy).length ?? 0
  return <div className={s.row}>
    <div className={s.grow}>
      <strong>{server.name}</strong>
      {v.error && <div className={s.problem}>{v.error}</div>}
      {data && <>
        <div>Docker {data.report.version || '版本未知'} · {data.host.platform} · 采集于 {stamp(data.report.observedAt)}</div>
        <div>容器 {data.containers.length} · 镜像 {data.images.length} · 卷 {data.volumes.length} · 网络 {data.report.networks.length}</div>
        {!!count && <Tag color="red">{count} 个容器异常</Tag>}
        {!!data.report.unavailable.length && <Tag color="orange">未获取 {data.report.unavailable.map(k => unavailable[k] ?? k).join('、')}</Tag>}
        <details>
          <summary>网络与引擎</summary>
          <Code label="引擎标识" value={data.host.engine} />
          <Code label="SSH 指纹" value={data.host.fingerprint} />
          {data.report.networks.map(net => <div key={net.name}>{net.name} · {net.driver} · {net.subnets.join('、')}</div>)}
        </details>
      </>}
    </div>
    <div className={s.actions}>
      <PageLink to="servers" label="服务器容器" params={{ server: server.id, tab: 'containers' }} />
      <Button onClick={retry}>{data ? '重新采集' : '重试此服务器'}</Button>
    </div>
  </div>
}

function Runtime({ server, item: c }: { server: Host; item: ContainerItem }) {
  return <div className={s.row}>
    <div className={s.grow}>
      <strong>{server.name} · {c.name}</strong> <Tag color={unhealthy(c) ? 'red' : 'default'}>{status[c.state] ?? c.state}</Tag>
      {c.health && <Tag>{status[c.health] ?? c.health}</Tag>}
      <div>重启 {c.restartCount} 次{c.state === 'exited' && ' · 退出码 ' + c.exitCode} · 网络 {c.network}</div>
      <div className={s.code}>{c.config?.imageRef || c.image}</div>
      {!!c.ports.length && <div>端口 {c.ports.join('、')}</div>}
      {c.mounts.map(m => <div key={m.destination} className={s.code}>{m.name || m.type} → {m.destination} · {m.access}</div>)}
    </div>
    <PageLink to="logs" label="查看日志" params={{ server: server.id, container: c.name }} />
  </div>
}

const views = [
  ['servers', '服务器概览'], ['containers', '容器'], ['error', '异常容器'], ['image', '镜像'], ['volume', '卷'], ['unused', '可预检回收'],
].map(([value, label]) => ({ value, label }))

export default function FleetReport({ scans, retry }: Props) {
  const [filter, search] = useState('')
  const [view, choose] = useState('servers')
  const [offset, page] = useState(0)
  const rows = useMemo(() => scans.flatMap(resources), [scans])
  const running = useMemo(() => scans.flatMap(v => (v.data?.containers ?? []).map(item => ({ server: v.server, item }))), [scans])
  const needle = filter.trim().toLowerCase()
  const matches = (...values: string[]) => !needle || values.some(v => v?.toLowerCase().includes(needle))
  const failed = scans.filter(v => v.error)
  const servers = scans.filter(v => matches(v.server.name, v.data?.host.engine || '', v.error || ''))
  const runtime = view === 'containers' || view === 'error'
  const containers = running.filter(({ server, item: c }) =>
    runtime && (view !== 'error' || unhealthy(c)) && matches(server.name, c.name, c.id, c.image, c.config?.imageRef || '', c.network, ...c.ports,
      ...c.mounts.flatMap(m => [m.name, m.destination])))
  const objects = rows.filter(v => (view === 'unused' ? !v.blocked : v.type === view) &&
    matches(v.server.name, v.id, v.name, ...v.refs, ...v.labels))
  const count = view === 'servers' ? servers.length : runtime ? containers.length : objects.length
  const end = offset + 20
  return <div className={s.stack}>
    <div className={s.actions}>
      <strong>已采集 {scans.length - failed.length} / {scans.length} 台</strong>
      <Button onClick={() => { choose('error'); page(0); search('') }}>异常容器 {running.filter(v => unhealthy(v.item)).length}</Button>
      <Button onClick={() => { choose('unused'); page(0); search('') }}>可预检回收 {rows.filter(v => !v.blocked).length} 项</Button>
      {!!failed.length && <Button onClick={() => retry(failed.map(v => v.server))}>重试失败的 {failed.length} 台</Button>}
    </div>
    <div className={s.fields}>
      <Select aria-label="诊断范围" value={view} options={views} onChange={v => { page(0); choose(v) }} />
      <Input allowClear aria-label="查找 Docker 资源" placeholder="服务器、容器、镜像、卷或挂载目录" value={filter}
        onChange={e => { page(0); search(e.target.value) }} />
    </div>
    <div>
      {view === 'servers' && servers.slice(offset, end).map(v => <Health key={v.server.id} v={v} retry={() => retry([v.server])} />)}
      {runtime && containers.slice(offset, end).map(({ server, item }) => <Runtime key={server.id + ':' + item.id} server={server} item={item} />)}
      {objects.slice(offset, end).map(v => <div className={s.row} key={v.key}>
        <div className={s.grow}>
          <strong>{v.server.name} · {v.type === 'image' ? '镜像' : '卷'} · {v.name}</strong>
          <div>占用 {size(v.bytes)}{v.type === 'image' && ' · 共享 ' + size(v.shared)}{!!v.created && ' · 创建于 ' + stamp(v.created)}</div>
          <div>可见引用 {v.refs.join('、') || '无'}</div>
          {v.type === 'image' ? <details>
            <summary>镜像标识、标签及摘要</summary>
            <Code label="镜像 ID" value={v.id} />
            {v.labels.map((x, i) => <div key={i} className={s.code}>{x}</div>)}
          </details> : <div>驱动 {v.labels[0]}</div>}
        </div>
        <Tag color={v.protected ? 'orange' : v.blocked ? 'default' : 'blue'}>{v.blocked || '可预检回收'}</Tag>
      </div>)}
      {!count && <div className={s.muted}>没有符合条件的结果。</div>}
    </div>
    {count > 20 && <div className={s.actions}>
      <Button disabled={!offset} onClick={() => page(offset - 20)}>上一页</Button>
      {offset + 1}–{Math.min(end, count)} / {count}
      <Button disabled={end >= count} onClick={() => page(end)}>下一页</Button>
    </div>}
    <span className={s.muted}>镜像的共享层可能被重复计入大小。可预检资源仍须逐项核对引用、保护状态与资源身份。</span>
  </div>
}
