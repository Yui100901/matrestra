import { Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ProjectServiceAddress, ServiceAddressSummary } from '../../api/generated'
import CopyValue from '../../patterns/CopyValue'
import { useNavigation } from '../../patterns/Navigation'
import { useBatchMatches } from './useBatchMatches'
import s from '../../patterns/Fields.module.css'

type Reading = { monitor: string; address: ServiceAddressSummary }
export type Readings = ReadonlyMap<string, Reading[]>
const labels: Record<string, string> = {
  pending: '待探测', offline: '不可达', unavailable: '采集不可用', healthy: '健康', unhealthy: '异常',
}

export function safeLink(value: string) {
  const url = URL.parse(value)
  return !!url && !url.username && !url.password && ['https:', 'http:'].includes(url.protocol) &&
    !/[\\\s]/.test(value)
}

async function load(client: Client, _scope: string, targets: string[]) {
  const page = await client.call('serviceMatches', { targets })
  const out: Array<[string, Reading]> = []
  for (const row of page.items) {
    for (const address of row.locations) {
      const target = targets[address.matchIndex ?? -1]
      if (target) out.push([target, { monitor: row.name, address }])
    }
  }
  return out
}

export function useReadings(client: Client, scope: string, services?: Array<{ addresses?: ProjectServiceAddress[] }>) {
  const { links } = useNavigation()
  const enabled = import.meta.env.MODE === 'complete' && links.some(link => link.id === 'services')
  const urls = enabled ? services?.flatMap(v => v.addresses?.map(a => a.url) ?? []) ?? [] : []
  return useBatchMatches(client, scope, urls.filter(v => safeLink(v) && !/[?#]/.test(v) &&
    new TextEncoder().encode(v).length <= 1024), load)
}

function Latest({ readings }: { readings: Reading[] }) {
  const { monitor, address } = readings.reduce((a, b) => (a.address.latest?.at ?? 0) >= (b.address.latest?.at ?? 0) ? a : b)
  const { health, latest } = address
  const color = health === 'healthy' ? 'success' : health === 'pending' ? 'default' : 'warning'
  const date = latest?.at ? new Date(latest.at) : null
  const title = [monitor, date?.toLocaleString(), readings.length > 1 && '取最近一次探测'].filter(Boolean).join(' · ')
  return <Tag title={title} color={color}>
    {labels[health] ?? '状态未知'}{latest && latest.status > 0 && ' · HTTP ' + latest.status}
    {date && <time dateTime={date.toISOString()}> · {date.toLocaleString('zh-CN', {
      month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    })}</time>}
  </Tag>
}

export default function AddressShortcut({ item, readings }: { item: ProjectServiceAddress; readings?: Readings }) {
  if (!safeLink(item.url)) return null
  const records = readings?.get(item.url)
  return <span className={s.actions}>
    <a className={s.wrap} href={item.url} title={item.url} target="_blank" rel="noopener noreferrer">{item.name} ↗</a>
    <CopyValue label={'复制访问地址 · ' + item.name} value={item.url} compact />
    {!!records?.length && <Latest readings={records} />}
  </span>
}
