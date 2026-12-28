import { useState } from 'react'
import { Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { SSHMetrics, SSHDisk, SSHHistoryPoint, SSHMountReport } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { endpoints } from '../../api/routes'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { bytes } from './ServerInfo'
import s from '../../patterns/Fields.module.css'

export type Sources = { ops?: boolean; delivery?: boolean; docker?: boolean }
type Props = { client: Client; data: SSHMetrics; sources: Sources }

function growthWindow(points: SSHHistoryPoint[], interval: number) {
  const last = points.at(-1)
  if (!last?.disk) return
  let since = last.at, used = last.disk.usedBytes, free = last.disk.availableBytes
  let increases = 0
  for (let i = points.length - 2; i >= 0; i--) {
    const prior = points[i]!, later = points[i + 1]!
    if (!later.continuous || !prior.disk || !later.disk || last.at - prior.at > 6 * 3600000 ||
        later.at - prior.at > interval * 3000) break
    if (prior.disk.usedBytes > later.disk.usedBytes || prior.disk.availableBytes < later.disk.availableBytes) break
    if (since - prior.at < 600000) continue
    if (used > prior.disk.usedBytes && free < prior.disk.availableBytes) increases++
    since = prior.at
    used = prior.disk.usedBytes
    free = prior.disk.availableBytes
  }
  const elapsed = last.at - since, depleted = free - last.disk.availableBytes
  if (increases < 3 || elapsed < 1800000 || depleted <= 0) return
  const remaining = last.disk.availableBytes * elapsed / depleted
  if (remaining > 365 * 86400000) return
  return { since, rate: depleted * 3600000 / elapsed, exhausted: last.at + remaining }
}

export function CapacityChange({ data, disk, points }: { data: SSHMetrics; disk: SSHDisk; points?: SSHHistoryPoint[] }) {
  const at = data.collection?.sampledAt
  if (!at) return null
  const stale = !['ready', 'partial'].includes(data.collection?.status ?? '') ||
    !!data.collection?.expiresAt && Date.now() >= data.collection.expiresAt
  const latest = points?.at(-1)
  const growth = !stale && points && latest?.disk?.mount === disk.mount && latest.at === data.points.at(-1)?.at &&
    latest.disk.totalBytes === disk.totalBytes && latest.disk.usedBytes === disk.usedBytes &&
    latest.disk.availableBytes === disk.availableBytes ? growthWindow(points, data.settings.intervalSeconds) : undefined
  if (growth) return <div className={growth.exhausted - Date.now() <= 86400000 ? s.problem : s.muted}>
    自 {new Date(growth.since).toLocaleString()} 起，每小时平均消耗 {bytes(Math.round(growth.rate))} 可用容量。
    若保持此增速，预计 {new Date(growth.exhausted).toLocaleString()} 耗尽。
  </div>
  const earlier = data.inspections.history.find(v => v.sample?.disks.some(d => d.mount === disk.mount) &&
    v.collection.sampledAt && at - v.collection.sampledAt >= 3600000)
  const before = earlier?.sample?.disks.find(d => d.mount === disk.mount)
  const delta = before && before.totalBytes === disk.totalBytes ? disk.usedBytes - before.usedBytes : undefined
  if (delta == null && !points) return null
  return <div className={s.muted}>
    {delta != null && earlier?.collection.sampledAt && <div>
      与 {new Date(earlier.collection.sampledAt).toLocaleString()} 同路径快照相比，已用容量{delta === 0 ? '无变化' :
        (delta > 0 ? '增加 ' : '减少 ') + bytes(Math.abs(delta))}
    </div>}
    {points && (stale ? '样本已失效，暂停估算。' : '近 6 小时内未取得同一可写挂载点至少 30 分钟的持续增长数据，暂不预测。')}
  </div>
}

function Records({ client, data, sources }: Props) {
  const { busy, run, error } = useAction()
  const [report, set] = useState<SSHMountReport>()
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
    <div className={s.muted}>按已登记路径匹配最近采样中的最长挂载点。下方的已用和可用容量对应整个挂载点。</div>
    {data.inspections.canInspect && paths.length > 0 && <div className={s.stack}>
      <div className={s.actions}><Button loading={busy} onClick={() => void run(async () => {
        set(undefined)
        set(await client.call('sshMountUsage', data.settings.target))
      })}>实测目录占用</Button><span className={s.muted}>只统计可读的运维及部署根目录，不跨文件系统。大目录可能超时。</span></div>
      {error && <span className={s.problem}>{error}</span>}
      {report && <div className={s.note}>
        <strong>实测于 {new Date(report.observedAt).toLocaleString()}</strong>
        {report.directories.map(v => <div key={v.root} className={s.row}>
          <div className={s.grow}><span className={s.code}>{v.root}</span>
            <div>{v.complete ? '所在挂载点 ' + v.mount : '未能完整统计，请核对目录权限和路径。'}</div></div>
          {v.complete && <strong>{bytes(v.bytes)}</strong>}
        </div>)}
        {report.directories.length > 1 && <small>目录可能嵌套或共享文件，请勿直接相加。</small>}
      </div>}
    </div>}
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
    {open && <Records key={JSON.stringify(props.data.settings.target)} {...props} />}
  </div>
}
