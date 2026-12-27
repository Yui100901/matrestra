import { Button, Input, Select, Tag } from 'antd'
import type { ServiceSummary } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import ResourceName from '../../patterns/ResourceName'
import NextStep from '../../patterns/NextStep'
import { date } from './Health'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  healthy: '健康', unhealthy: '异常', pending: '尚未探测', offline: '无法连接', unavailable: '采集不可用',
}
const options = [{ value: '', label: '全部状态' }, { value: 'alerts', label: '有告警' },
  ...Object.entries(labels).map(([value, label]) => ({ value, label }))]
const size = 12

export function Status({ item }: { item: ServiceSummary }) {
  const color = item.health === 'healthy' ? 'green' : item.health === 'pending' ? undefined : 'orange'
  return <div className={s.actions}>
    <Tag color={color}>{labels[item.health] ?? '状态待核对'}</Tag>
    {item.alerts ? <Tag color="red">{item.alerts} 条告警</Tag> : <span className={s.muted}>无当前告警</span>}
    <span className={s.muted}>最近检查 {date(item.lastAt)}</span>
  </div>
}

export type Selection = { keyword: string; filter: string; offset: number }
export const clearSelection = { keyword: '', filter: '', offset: 0 }

export default function Directory({ items, selection, change }: {
  items: ServiceSummary[]; selection: Selection; change: (value: Selection) => void
}) {
  const { navigate } = useNavigation()
  const { keyword, filter, offset } = selection
  const term = keyword.trim().toLowerCase()
  const matches = items.filter(v => (!filter || (filter === 'alerts' ? v.alerts > 0 : v.health === filter))
    && [v.name, v.owner, v.id].some(part => part.toLowerCase().includes(term)))
  const start = Math.min(offset, Math.max(0, Math.floor((matches.length - 1) / size) * size))
  const rows = matches.slice(start, start + size)
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>查找服务<Input allowClear aria-label="筛选服务" placeholder="名称、负责人或编号"
        value={keyword} onChange={e => change({ keyword: e.target.value, filter, offset: 0 })} /></label>
      <div className={s.field}>健康状态<Select aria-label="筛选服务状态" options={options} value={filter}
        onChange={next => change({ keyword, filter: next, offset: 0 })} /></div>
    </div>
    {!rows.length ? <NextStep kind="filtered" clear={() => change(clearSelection)} /> : <>
      <div className={s.actions}>
        <span className={s.muted} role="status">显示 {start + 1}–{start + rows.length}，共 {matches.length} 项服务</span>
        {(keyword || filter) && <Button onClick={() => change(clearSelection)}>清空条件</Button>}
        {matches.length > size && <>
          <Button disabled={!start} onClick={() => change({ ...selection, offset: start - size })}>上一页服务</Button>
          <Button disabled={start + rows.length >= matches.length} onClick={() => change({ ...selection, offset: start + size })}>下一页服务</Button>
        </>}
      </div>
      {rows.map(v => <div key={v.id} className={s.row} data-list-row={v.id} role="group" aria-label={'服务 ' + v.name}>
        <div className={s.grow}>
          <ResourceName to="services" name={v.name} params={{ service: v.id }} /> · {v.owner}
          <div>{v.addresses} 个地址 · {v.enabled ? '定时' : '手动'}</div>
          <Status item={v} />
        </div>
        <Button onClick={() => navigate('/console/services?' + new URLSearchParams({ service: v.id }))}>服务详情</Button>
      </div>)}
    </>}
  </div>
}
