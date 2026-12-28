import { useState } from 'react'
import { Button, Input, Select, Tag } from 'antd'
import type { ServiceDetail, ServiceObservation } from '../../api/generated'
import type { Filters } from '../../patterns/visits'
import type { Context } from '../account/Workspace'
import { useRead } from '../../patterns/useRead'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import s from '../../patterns/Fields.module.css'
import css from './Monitor.module.css'
import Trend from './Trend'
import IncidentPanel from './IncidentPanel'

const labels: Record<string, string> = {
  status: '状态码异常', timeout: '探测超时', certificate: '证书校验失败', certificate_expiring: '证书即将到期',
  certificate_expired: '证书已过期', latency: '响应过慢', blocked: '目标被访问策略阻止', resolution: '域名解析失败',
  unreachable: '无法连接', inactive: '采集器停用或授权失效', authentication: '认证失败', fingerprint: '主机指纹变化',
  open: '告警中', pending: '未到阈值', muted: '维护静默', recovered: '已恢复', retired: '地址已移除',
  good: '有效', bad: '失败', unavailable: '不可用', valid: '已验证', expiring: '即将到期', expired: '已过期', invalid: '不可信',
  response: '收到响应', connect: '建立连接', tls: 'TLS 校验', dns: '域名解析', collector: '采集', policy: '访问策略',
}
export const label = (s: string) => labels[s] || s
export const date = (t: number) => t ? new Date(t).toLocaleString() : '暂无记录'

function Result({ data: o }: { data: ServiceObservation }) {
  return <>
    <div className={s.actions}>
      <Tag color={o.cause ? 'orange' : o.quality === 'good' ? 'green' : 'default'}>{o.cause ? label(o.cause) : o.quality === 'good' ? '健康' : '服务状态未知'}</Tag>
      {!!o.status && <span>HTTP {o.status}</span>}<span>{o.value} {o.unit}</span>
    </div>
    <div className={s.muted}>{date(o.at)} · {label(o.stage)} · {o.quality === 'good' ? '采样有效' : o.quality === 'bad' ? '采样失败' : o.quality === 'unavailable' ? '无采样数据' : '采样质量未知'}</div>
    {o.source === 'https' && <div>证书{!o.certificate || o.certificate === 'none' ? '未取得' : label(o.certificate)}{o.expiresAt ? ' · 到期 ' + date(o.expiresAt) : ''}</div>}
  </>
}

export type HistoryFilter = NonNullable<Filters['serviceHistory']>
export const clearHistory: HistoryFilter = { from: '', to: '', events: false, history: false }

type Props = Pick<Context, 'account' | 'client'> & {
  detail: ServiceDetail; filter: HistoryFilter; change: (filter: HistoryFilter) => void
  busy: boolean; probe: (id: string) => void
}

export default function Health({ detail: d, client, account, filter, change, busy, probe }: Props) {
  const p = d.policy
  const [focus, select] = useState('')
  const target = p.addresses.some(a => a.id === focus) ? focus : ''
  const name = (id: string) => p.addresses.find(v => v.id === id)?.label ?? id
  const { params, replaceQuery } = useNavigation()
  const incident = params.getAll('incident').length === 1 ? params.get('incident') : null
  const active = d.incidents.find(v => v.id === incident)
  const event = d.events.find(v => v.incidentId === incident && String(v.at) === params.get('incidentAt'))
  function openIncident(id?: string, at?: number) {
    replaceQuery(q => {
      if (id) q.set('incident', id)
      else q.delete('incident')
      if (at) q.set('incidentAt', String(at))
      else q.delete('incidentAt')
    })
  }
  const hosts = p.addresses.some(v => v.source === 'ssh')
    && account.scoped.includes('nodes.read') && account.scoped.includes('ssh.read')
  const nodes = useRead(client, 'nodeList', hosts)
  const access = useRead(client, 'capabilities', hosts)
  const visible = new Set(access.data?.objects.filter(t => t.module === 'ssh' && t.actions.includes('ssh.read')).map(t => t.id))
  const servers = nodes.data?.filter(n => n.kind === 'server' && visible.has(n.id))
  const start = filter.from ? Date.parse(filter.from) : -Infinity
  const end = filter.to ? Date.parse(filter.to) : Infinity
  const within = (at: number) => at >= start && at < end
  const observations = d.history.filter(o => within(o.at) && (!target || o.target === target))
  const events = d.events.filter(e => within(e.at) && (!target || e.target === target))
  const incidents = d.incidents.filter(i => (!target || i.target === target) && i.openedAt < end && (!i.closedAt || i.closedAt >= start))
  function range(field: 'from' | 'to', value: string) {
    change({ ...filter, [field]: value, history: true })
  }
  function recent(hours: number) {
    const to = new Date()
    to.setSeconds(0, 0)
    to.setMinutes(to.getMinutes() + 1)
    const local = (d: Date) => new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
    change({ ...filter, from: local(new Date(to.getTime() - hours * 3600000)), to: local(to) })
  }
  return <>
    <div>{p.owner} · 修订 {p.revision} · {p.enabled ? '每 ' + p.intervalSeconds + ' 秒' : '仅手动探测'} · 连续 {p.failures} 次异常告警</div>
    {p.windowStart > 0 ? <div className={s.note}>维护窗口　{date(p.windowStart)} 至 {date(p.windowEnd)}</div> :
      <span className={s.muted}>未设置维护窗口</span>}
    <div className={s.actions}><strong>监控位置 · {p.addresses.length}</strong>
      <span className={s.muted}>最新结果与耗时趋势，绿色为健康，橙色为异常，灰色为不可用。</span>
    </div>
    <div className={css.targets}>{p.addresses.map(a => {
      const latest = d.latest.find(o => o.target === a.id)
      const host = a.source === 'ssh' && servers?.find(n => n.id === a.target)
      return <div key={a.id} className={css.target} role="group" aria-label={'监控位置 ' + a.label}>
        <div className={css.rowTitle}>
          <strong>{a.label} · {a.source.toUpperCase()}</strong>
          {d.canProbe && <Button size="small" disabled={busy} onClick={() => probe(a.id)}>探测此位置</Button>}
        </div>
        <div className={s.code}>{host ? host.name : a.target}</div>
        {host && <div className={s.actions}>
          <PageLink to="servers" params={{ server: host.id }} label="查看服务器" />
          <PageLink to="services" params={{ view: 'systemd', node: host.id }} label="查看服务器服务" />
          {account.scoped.includes('logs.read') && <PageLink to="logs" params={{node:host.id}} label="查看此服务器日志"/>}
        </div>}
        <div>{latest ? <Result data={latest} /> : '等待首次探测'}</div>
        {latest?.cause === 'blocked' && <div className={s.problem}>
          请核对服务地址，内网目标需要管理员授权。
          {account.permissions.includes('platform.modules') && <PageLink to="services" params={{ networks: '1', service:p.id, location:a.id }} label="内网放行" />}
        </div>}
        <div className={s.muted}>
          <div>超时 {a.timeoutMs} ms{a.expectedStatus > 0 ? ' · 期望 ' + a.expectedStatus : ''}
            {a.latencyMs > 0 && ' · 耗时阈值 ' + a.latencyMs + ' ms'}{a.warnDays ? ' · 提前 ' + a.warnDays + ' 天预警' : ''}</div>
        </div>
        <Trend title={a.label} samples={d.history.filter(o => o.target === a.id && within(o.at))} />
      </div>
    })}</div>
    <div className={s.actions}>
      <strong className={s.grow}>告警与历史</strong>
      <Button size="small" onClick={() => recent(1)}>近 1 小时</Button>
      <Button size="small" onClick={() => recent(24)}>近 24 小时</Button>
      <Button size="small" onClick={() => recent(168)}>近 7 天</Button>
    </div>
    <div className={s.fields}>
      <label className={s.field}>开始时间<Input type="datetime-local" aria-label="观测开始时间" value={filter.from} onChange={e => range('from', e.target.value)} /></label>
      <label className={s.field}>结束时间<Input type="datetime-local" aria-label="观测结束时间" value={filter.to} onChange={e => range('to', e.target.value)} /></label>
      <div className={s.field}>监控位置<Select aria-label="筛选历史位置" value={target} onChange={select}
        options={[{ value: '', label: '所有位置' }, ...p.addresses.map(a => ({ value: a.id, label: a.label }))]} /></div>
    </div>
    <div className={s.actions}>
      <div className={s.muted}>按本地时间筛选已加载的趋势、事件和历史，最多 120 次观测。含开始、不含结束。位置状态始终显示最新结果。</div>
      {(filter.from || filter.to) && <Button onClick={() => change(clearHistory)}>清除时间</Button>}
    </div>
    {!(start < end) ? <span role="alert" className={s.problem}>结束时间须晚于开始时间。</span> : <>
      <strong>告警事件</strong>
      {!incidents.length && <div className={s.muted}>{filter.from || filter.to || target ? '本时段没有匹配的告警' : '暂无异常'}</div>}
      {incidents.map(i => <div key={i.id} className={s.row}>
        <div className={s.grow}><Tag color={i.state === 'open' ? 'red' : 'default'}>{label(i.state)}</Tag>
          {name(i.target)} · {label(i.cause)} · 连续 {i.count} 次
          <div className={s.muted}>{i.notified ? '通知已受理' : '无已受理通知'} · {i.closedAt ? '持续 ' + Math.ceil((i.closedAt - i.openedAt) / 1000) + ' 秒' : '尚未关闭'}</div>
          <div><CopyableID value={i.id} label="复制告警编号" /></div><div>{date(i.openedAt)}{i.closedAt > 0 && ' 至 ' + date(i.closedAt)}</div>
        </div>
        <Button disabled={busy} onClick={() => openIncident(i.id)}>故障协作与附近变更</Button>
      </div>)}
      <details open={filter.events} onToggle={e => {
        if (e.currentTarget.open !== filter.events) change({ ...filter, events: e.currentTarget.open })
      }}><summary>事件时间线 · 最近 {d.events.length} 条{(filter.from || filter.to || target) && '，匹配 ' + events.length + ' 条'}</summary>
        {events.map((e, n) => <div key={n} className={s.row}>
          <span className={s.grow}>{date(e.at)} · {name(e.target)} · {label(e.kind)} · {label(e.cause)}{e.muted && ' · 已静默'}</span>
          {e.incidentId && <Button size="small" disabled={busy} onClick={() => openIncident(e.incidentId, e.at)}>查看事件附近变更</Button>}
        </div>)}
      </details>
      <details open={filter.history} onToggle={e => {
        if (e.currentTarget.open !== filter.history) change({ ...filter, history: e.currentTarget.open })
      }}><summary>观测历史 · 最近 {d.history.length} 条{(filter.from || filter.to || target) && '，匹配 ' + observations.length + ' 条'}</summary>
        {observations.map(o => <div key={o.id} className={s.row}><strong>{name(o.target)} · {o.source.toUpperCase()}</strong><div className={s.grow}><Result data={o} /></div></div>)}
      </details>
    </>}
    {incident && /^[a-zA-Z0-9_.:-]{1,128}$/.test(incident) && <IncidentPanel key={incident}
      client={client} incident={{ serviceId: p.id, incidentId: incident }} eventAt={event?.at}
      title={p.name + (event ? ' · ' + name(event.target) + ' · ' + label(event.kind) + ' · ' + date(event.at) :
        active ? ' · ' + name(active.target) + ' · ' + date(active.openedAt) : '')}
      close={() => openIncident()} />}
  </>
}
