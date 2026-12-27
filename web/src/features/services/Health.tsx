import { Button, Input, Tag } from 'antd'
import type { ServiceDetail, ServiceObservation } from '../../api/generated'
import type { Filters } from '../../patterns/visits'
import type { Context } from '../account/Workspace'
import { useRead } from '../../patterns/useRead'
import { PageLink } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  status: '状态码异常', timeout: '探测超时', certificate: '证书校验失败', certificate_expiring: '证书即将到期',
  certificate_expired: '证书已过期', latency: '响应过慢', blocked: '目标被访问策略阻止', resolution: '域名解析失败',
  unreachable: '无法连接', inactive: '采集器停用或授权失效', authentication: '认证失败', fingerprint: '主机指纹变化',
  open: '告警中', pending: '未到阈值', muted: '维护静默', recovered: '已恢复', retired: '地址已移除',
  good: '有效', bad: '失败', unavailable: '不可用', valid: '已验证', expiring: '即将到期', expired: '已过期', invalid: '不可信',
}
export const label = (s: string) => labels[s] || s
export const date = (t: number) => t ? new Date(t).toLocaleString() : '暂无记录'

function Result({ data: o }: { data: ServiceObservation }) {
  return <>
    <div className={s.actions}>
      <Tag color={o.cause ? 'orange' : 'green'}>{o.cause ? label(o.cause) : '健康'}</Tag>
      {!!o.status && <span>HTTP {o.status}</span>}<span>{o.value} {o.unit}</span>
    </div>
    <div className={s.muted}>{date(o.at)} · {o.stage} · 质量{label(o.quality)}</div>
    {o.source === 'https' && <div>证书{!o.certificate || o.certificate === 'none' ? '未取得' : label(o.certificate)}{o.expiresAt ? ' · 到期 ' + date(o.expiresAt) : ''}</div>}
  </>
}

export type HistoryFilter = NonNullable<Filters['serviceHistory']>
export const clearHistory: HistoryFilter = { from: '', to: '', events: false, history: false }

type Props = Pick<Context, 'account' | 'client'> & {
  detail: ServiceDetail; filter: HistoryFilter; change: (filter: HistoryFilter) => void
}

export default function Health({ detail: d, client, account, filter, change }: Props) {
  const p = d.policy
  const name = (id: string) => p.addresses.find(v => v.id === id)?.label ?? id
  const hosts = p.addresses.some(v => v.source === 'ssh')
    && account.scoped.includes('nodes.read') && account.scoped.includes('ssh.read')
  const nodes = useRead(client, 'nodeList', hosts)
  const access = useRead(client, 'capabilities', hosts)
  const visible = new Set(access.data?.objects.filter(t => t.module === 'ssh' && t.actions.includes('ssh.read')).map(t => t.id))
  const servers = nodes.data?.filter(n => n.kind === 'server' && visible.has(n.id))
  const start = filter.from ? Date.parse(filter.from) : -Infinity
  const end = filter.to ? Date.parse(filter.to) : Infinity
  const within = (at: number) => at >= start && at < end
  const observations = d.history.filter(o => within(o.at))
  const events = d.events.filter(e => within(e.at))
  const incidents = d.incidents.filter(i => i.openedAt < end && (!i.closedAt || i.closedAt >= start))
  function range(field: 'from' | 'to', value: string) {
    change({ ...filter, [field]: value, history: true })
  }
  return <>
    <div>{p.owner} · 修订 {p.revision} · {p.enabled ? '每 ' + p.intervalSeconds + ' 秒' : '仅手动探测'} · 连续 {p.failures} 次异常告警</div>
    {p.windowStart > 0 ? <div className={s.note}>维护窗口　{date(p.windowStart)} 至 {date(p.windowEnd)}</div> :
      <span className={s.muted}>未设置维护窗口</span>}
    {p.addresses.map(a => {
      const latest = d.latest.find(o => o.target === a.id)
      const host = a.source === 'ssh' && servers?.find(n => n.id === a.target)
      return <div key={a.id} className={s.row}>
        <div className={s.grow}>
          <strong>{a.label}</strong> · {a.source.toUpperCase()}
          <div className={s.code}>{a.target}</div>
          {host && <PageLink to="nodes" params={{ node: host.id }} label="查看服务器" />}
          <div>超时 {a.timeoutMs} ms{a.expectedStatus > 0 ? ' · 期望 ' + a.expectedStatus : ''}
            {a.latencyMs > 0 && ' · 耗时阈值 ' + a.latencyMs + ' ms'}{a.warnDays ? ' · 提前 ' + a.warnDays + ' 天预警' : ''}</div>
        </div>
        <div className={s.grow}>{latest ? <Result data={latest} /> : '等待首次探测'}</div>
      </div>
    })}
    <strong>告警与历史</strong>
    <div className={s.fields}>
      <label className={s.field}>开始时间<Input type="datetime-local" aria-label="观测开始时间" value={filter.from} onChange={e => range('from', e.target.value)} /></label>
      <label className={s.field}>结束时间<Input type="datetime-local" aria-label="观测结束时间" value={filter.to} onChange={e => range('to', e.target.value)} /></label>
    </div>
    <div className={s.actions}>
      <div className={s.muted}>按本地时间筛选最近记录，含开始、不含结束。上方端点显示最新结果。</div>
      {(filter.from || filter.to) && <Button onClick={() => change(clearHistory)}>清除时间</Button>}
    </div>
    {!(start < end) ? <span role="alert" className={s.problem}>结束时间须晚于开始时间。</span> : <>
      <strong>告警事件</strong>
      {!incidents.length && <div className={s.muted}>{filter.from || filter.to ? '本时段没有匹配的告警' : '暂无异常'}</div>}
      {incidents.map(i => <div key={i.id} className={s.row}>
        <div className={s.grow}><Tag color={i.state === 'open' ? 'red' : 'default'}>{label(i.state)}</Tag>
          {name(i.target)} · {label(i.cause)} · 连续 {i.count} 次
          <div><CopyableID value={i.id} label="复制告警编号" /></div><div>{date(i.openedAt)}{i.closedAt > 0 && ' 至 ' + date(i.closedAt)}</div>
        </div>
      </div>)}
      <details open={filter.events} onToggle={e => {
        if (e.currentTarget.open !== filter.events) change({ ...filter, events: e.currentTarget.open })
      }}><summary>事件时间线 · 最近 {d.events.length} 条{(filter.from || filter.to) && '，匹配 ' + events.length + ' 条'}</summary>
        {events.map((e, n) => <div key={n} className={s.row}>{date(e.at)} · {name(e.target)} · {label(e.kind)} · {label(e.cause)}{e.muted && ' · 已静默'}</div>)}
      </details>
      <details open={filter.history} onToggle={e => {
        if (e.currentTarget.open !== filter.history) change({ ...filter, history: e.currentTarget.open })
      }}><summary>观测历史 · 最近 {d.history.length} 条{(filter.from || filter.to) && '，匹配 ' + observations.length + ' 条'}</summary>
        {observations.map(o => <div key={o.id} className={s.row}><strong>{name(o.target)} · {o.source.toUpperCase()}</strong><div className={s.grow}><Result data={o} /></div></div>)}
      </details>
    </>}
  </>
}
