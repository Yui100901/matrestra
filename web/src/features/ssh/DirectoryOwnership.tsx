import { useState } from 'react'
import { Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { SSHMetrics, SSHDisk } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { bytes } from './ServerInfo'
import s from '../../patterns/Fields.module.css'

export type Sources = { ops?: boolean; delivery?: boolean; docker?: boolean }
type Props = { client: Client; data: SSHMetrics; sources: Sources }

export function CapacityChange({ data, disk }: { data: SSHMetrics; disk: SSHDisk }) {
  const at = data.collection?.sampledAt
  if (!at) return null
  const earlier = data.inspections.history.find(v => v.sample && v.collection.sampledAt && at - v.collection.sampledAt >= 3600000 &&
    v.sample.disks.some(d => d.mount === disk.mount && d.totalBytes === disk.totalBytes))
  const before = earlier?.sample?.disks.find(d => d.mount === disk.mount)
  if (!before || !earlier?.collection.sampledAt) return null
  const hours = (at - earlier.collection.sampledAt) / 3600000
  const growth = disk.usedBytes - before.usedBytes
  const remaining = growth > 0 ? Math.ceil(disk.availableBytes / growth * hours) : undefined
  return <div className={s.muted}>
    与 {new Date(earlier.collection.sampledAt).toLocaleString()} 快照相比，已用容量{growth === 0 ? '无变化' :
      (growth > 0 ? '增加 ' : '减少 ') + bytes(Math.abs(growth))}
    {remaining != null && remaining <= 8760 && ' · 若保持该增速，约 ' + remaining + ' 小时后用尽可用容量'}
  </div>
}

function Records({ client, data, sources }: Props) {
  const id = data.settings.target.nodeId
  const ops = useQuery(client, 'opsSettings', { id }, !!sources.ops && !!endpoints.opsSettings)
  const plans = useRead(client, 'opsList', !!ops.data && !!endpoints.opsList)
  const delivery = useQuery(client, 'deliverySettings', {}, !!sources.delivery && !!endpoints.deliverySettings)
  const archive = useQuery(client, 'serverDockerRecords', { serverId: id, id: '', offset: 0 }, !!sources.docker && !!endpoints.serverDockerRecords)
  const disks = [...(data.sample?.disks ?? [])].sort((a, b) => b.mount.length - a.mount.length)
  const root = ops.data?.policy.root || ops.data?.baseRoot
  const host = delivery.data?.hosts.find(v => v.nodeId === id && v.deploy)
  const paths = [
    ...(root ? [{ title: '运维文件根目录', path: root, plan: '' }] : []),
    ...(host?.root ? [{ title: '部署目录', path: host.root, plan: '' }] : []),
    ...(root && plans.data ? plans.data.plans.flatMap(({ definition: d }) =>
      d.nodes.includes(id) && d.path && ['read', 'write'].includes(d.kind) ? [{ title: d.name, path: root + '/' + d.path, plan: d.id }] : []) : []),
  ]
  const archives = archive.data?.items.filter(v => v.kind === 'archive' && v.state === 'success') ?? []
  const errors = [ops.error, delivery.error, plans.error, archive.error].filter(Boolean)
  return <div className={s.stack}>
    <div className={s.muted}>按已登记路径匹配最近采样中的最长挂载点。容量为整个挂载点的用量，目录本身的大小未知。</div>
    {!!errors.length && <span className={s.problem}>部分来源未配置或不可读，仅显示已取得的记录。</span>}
    {paths.map(v => {
      const disk = disks.find(d => d.mount === '/' || v.path === d.mount || v.path.startsWith(d.mount + '/'))
      return <div key={v.title + v.path + v.plan} className={s.row}>
        <div className={s.grow}>
          <strong>{v.title}</strong>
          <div className={s.code}>{v.path}</div>
          {disk ? <span><Tag>{disk.mount}</Tag>已用 {bytes(disk.usedBytes)} · 可用 {bytes(disk.availableBytes)}</span> : '挂载点未知'}
        </div>
        {v.plan && <PageLink to="ops" params={{ plan: v.plan }} label="查看关联方案" />}
      </div>
    })}
    {!!archives.length && <div>
      <strong>近期镜像归档</strong>
      {archives.map(v => <div key={v.id} className={s.row}>
        <span className={s.grow}>{v.name} · 归档时 {bytes(v.bytes)} · {new Date(v.finishedAt).toLocaleString()}</span>
      </div>)}
      <div className={s.muted}>归档时使用的相对路径和大小仅供追溯，文件之后可能已移除或迁移。</div>
    </div>}
    {!paths.length && !archives.length && <span className={s.muted}>尚未取得可见的目录归属记录。</span>}
    <div className={s.actions}>
      {ops.data && <PageLink to="ops" params={{ settings: id }} label="运维目录设置" />}
      {delivery.data && <PageLink to="servers" params={{ server: id, tab: 'delivery' }} label="部署目录设置" />}
      {archive.data && <PageLink to="servers" params={{ server: id, tab: 'containers' }} label="容器与镜像用量" />}
    </div>
  </div>
}

export default function DirectoryOwnership(props: Props) {
  const [open, change] = useState(false)
  const v = props.sources
  if (!v.ops && !v.delivery && !v.docker) return null
  return <div className={s.stack}>
    <div><Button onClick={() => change(!open)}>{open ? '收起目录归属' : '查看目录归属'}</Button></div>
    {open && <Records {...props} />}
  </div>
}
