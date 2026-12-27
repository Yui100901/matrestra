import { Button, Input, Select, Tag } from 'antd'
import { BellOutlined, CheckCircleOutlined, ClockCircleOutlined, DashboardOutlined, SearchOutlined, WarningOutlined } from '@ant-design/icons'
import type { ServiceSummary } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import ResourceName from '../../patterns/ResourceName'
import RelatedLogs from '../../patterns/RelatedLogs'
import NextStep from '../../patterns/NextStep'
import { date, label } from './Health'
import s from '../../patterns/Fields.module.css'
import css from './Monitor.module.css'

const labels: Record<string, string> = {
  healthy: '健康', unhealthy: '异常', pending: '尚未探测', offline: '无法连接', unavailable: '采集不可用',
}
const options = [{ value: '', label: '全部状态' }, { value: 'alerts', label: '有告警' }, { value: 'issues', label: '需关注' },
  ...Object.entries(labels).map(([value, label]) => ({ value, label }))]
const size = 12
const modes = [{ value: '', label: '全部方式' }, { value: 'auto', label: '定时探测' }, { value: 'manual', label: '手动探测' }]
const summaries = [
  { key: '', text: '全部服务', icon: <DashboardOutlined /> },
  { key: 'healthy', text: '健康', icon: <CheckCircleOutlined /> },
  { key: 'issues', text: '需关注', icon: <WarningOutlined /> },
  { key: 'pending', text: '尚未探测', icon: <ClockCircleOutlined /> },
  { key: 'alerts', text: '有告警', icon: <BellOutlined /> },
]

function matchesStatus(v: ServiceSummary, filter: string) {
  if (filter === 'alerts') return v.alerts > 0
  if (filter === 'issues') return !['healthy', 'pending'].includes(v.health)
  return !filter || v.health === filter
}

export function Status({ item }: { item: ServiceSummary }) {
  const color = item.health === 'healthy' ? 'green' : item.health === 'pending' ? undefined : 'orange'
  return <div className={s.actions}>
    <Tag color={color}>{labels[item.health] ?? '状态待核对'}</Tag>
    {item.alerts ? <Tag color="red">{item.alerts} 条告警</Tag> : <span className={s.muted}>无当前告警</span>}
    <span className={s.muted}>最近检查 {date(item.lastAt)}</span>
  </div>
}

export type Selection = { keyword: string; filter: string; offset: number; kind: string; order: string }
export const clearSelection: Selection = { keyword: '', filter: '', offset: 0, kind: '', order: '' }

type Props = {
  items: ServiceSummary[]
  selection: Selection
  change: (value: Selection) => void
  logs: boolean
  busy: boolean
  probe: (item: ServiceSummary) => void
  edit?: (item: ServiceSummary) => void
}

export default function Directory({ items, selection, change, logs, busy, probe, edit }: Props) {
  const { navigate } = useNavigation()
  const { keyword, filter, offset, order: mode, kind } = selection
  const term = keyword.trim().toLowerCase()
  const sources = [...new Set(items.flatMap(v => v.locations.map(a => a.source)))].sort()
  const filtered = items.filter(v => {
    if (mode && v.enabled !== (mode === 'auto')) return false
    const named = [v.name, v.owner, v.id].some(part => part.toLowerCase().includes(term))
    return v.locations.some(a => (!kind || a.source === kind) && (named || a.label.toLowerCase().includes(term)))
  })
  const matches = filtered.filter(v => matchesStatus(v, filter))
  const start = Math.min(offset, Math.max(0, Math.floor((matches.length - 1) / size) * size))
  const rows = matches.slice(start, start + size)
  const update = (next: Partial<Selection>) => change({ ...selection, offset: 0, ...next })
  return <div className={s.stack}>
    <div className={css.metrics} role="group" aria-label="按服务状态筛选">
      {summaries.map(v => <button type="button" key={v.key} aria-pressed={filter === v.key}
        onClick={() => update({ filter: filter === v.key ? '' : v.key })}>
        <span>{v.icon} {v.text}</span>
        <b>{filtered.filter(item => matchesStatus(item, v.key)).length}</b>
      </button>)}
    </div>
    <div className={css.filters}>
      <Input allowClear aria-label="筛选服务" prefix={<SearchOutlined />} placeholder="服务、位置、负责人或编号"
        value={keyword} onChange={e => update({ keyword: e.target.value })} />
      <Select aria-label="筛选服务状态" options={options} value={filter} onChange={filter => update({ filter })} />
      <Select aria-label="筛选探测来源" value={kind} onChange={kind => update({ kind })}
        options={[{ value: '', label: '全部来源' }, ...sources.map(value => ({ value, label: value.toUpperCase() }))]} />
      <Select aria-label="筛选探测方式" options={modes} value={mode} onChange={order => update({ order })} />
    </div>
    {!rows.length ? <NextStep kind="filtered" clear={() => change(clearSelection)} /> : <>
      <div className={s.actions}>
        <span className={s.muted} role="status">显示 {start + 1}–{start + rows.length}，共 {matches.length} 项服务</span>
        {(keyword || filter || kind || mode) && <Button onClick={() => change(clearSelection)}>清空条件</Button>}
        {matches.length > size && <>
          <Button disabled={!start} onClick={() => update({ offset: start - size })}>上一页服务</Button>
          <Button disabled={start + rows.length >= matches.length} onClick={() => update({ offset: start + size })}>下一页服务</Button>
        </>}
      </div>
      <div>{rows.map(v => <div key={v.id} className={css.entry} data-list-row={v.id} role="group" aria-label={'服务 ' + v.name}>
        <div className={css.rowTitle}>
          <div>
            <ResourceName to="services" name={v.name} params={{ service: v.id }} />
            <div className={s.muted}>{v.owner} · {v.addresses} 个位置 · {v.enabled ? '每 ' + v.intervalSeconds + ' 秒' : '手动探测'}</div>
          </div>
          <Status item={v} />
        </div>
        <div className={css.locations}>
          {v.locations.map(a => <span key={a.id} className={css.location} data-health={a.health}
            title={[labels[a.health], a.latest && date(a.latest.at)].filter(Boolean).join(' · ')}>
            <i />{a.label} · {a.source.toUpperCase()}
            {a.latest && (a.latest.cause ? ' · ' + label(a.latest.cause) : ' · ' + a.latest.value + ' ms')}
          </span>)}
        </div>
        <div className={s.actions}>
          <Button onClick={() => navigate('/console/services?' + new URLSearchParams({ service: v.id }))}>服务详情</Button>
          {v.canProbe && <Button disabled={busy} onClick={() => probe(v)}>立即探测</Button>}
          {logs && <RelatedLogs kind="service" id={v.id} label="查看日志" />}
          {edit && v.canManage && <Button type="text" disabled={busy} onClick={() => edit(v)}>设置监控</Button>}
        </div>
      </div>)}</div>
    </>}
  </div>
}
