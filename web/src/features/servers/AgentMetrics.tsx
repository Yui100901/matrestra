import { useEffect, useState } from 'react'
import { Button } from 'antd'
import type { Device, Reading } from '../../api/generated'
import type { Client } from '../../api/client'
import { endpoints } from '../../api/routes'
import { connected } from '../../patterns/deviceSession'
import { NodeLink } from '../../patterns/Navigation'
import { Details } from '../../patterns/Review'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

const unavailable: Record<string, string> = {
  permission: '权限不足', unavailable: '系统计数器不可用', reset: '计数器重置', empty: '容量为空',
}

function display(r?: Reading): string {
  if (!r) return '等待上报'
  try { return String(JSON.parse(r.valueJson)) } catch { return '读数无效' }
}

function metric(rows: Map<string, Reading>, key: string, at: number) {
  const state = rows.get(key + '_status')
  const value = rows.get(key)
  if (!state || state.sampledAt !== at) return '等待本次采集'
  if (display(state) !== 'ok') return unavailable[display(state)] ?? '未知'
  if (value?.sampledAt !== at) return '等待本次读数'
  return display(value) + '%'
}

export default function AgentMetrics({ device, client, allowed, scope }: {
  device: Device; client: Client; allowed: boolean; scope: string
}) {
  const [now, tick] = useState(Date.now)
  const [version, refresh] = useState(0)
  const online = connected(device, now) && device.nodeAgent
  const observe = !!(online && device.agentMetrics && endpoints.telemetryRead && allowed)
  const view = useQuery(client, 'telemetryRead', { id: device.node.id }, observe,
    [scope, device.generation, device.node.revision, version].join(':'))
  useEffect(() => {
    if (!observe) return
    const clock = window.setInterval(() => tick(Date.now()), 1000)
    const poll = window.setInterval(() => { if (!document.hidden) refresh(n => n + 1) }, 30000)
    return () => { window.clearInterval(clock); window.clearInterval(poll) }
  }, [observe])
  const values = view.data?.properties.flatMap(p => p.actual ?? []).filter(r =>
    r.generation === device.generation && r.typeId === device.node.typeId && r.capability === device.node.version &&
    r.quality === 'good' && r.disposition === 'current') ?? []
  const rows = new Map(values.map(r => [r.key, r]))
  const at = Math.max(0, ...values.map(r => r.sampledAt))
  const latest = values.filter(r => r.sampledAt === at)
  const expired = latest.some(r => r.stale || r.freshUntil <= now)
  const message = !endpoints.telemetryRead ? '安装包未提供观测模块' :
    !allowed ? '需要本节点的属性读取权限或启用观测模块' :
    !online ? '等待节点代理连接' : !device.agentMetrics ? '本次连接未开启采集' :
    view.error || (!view.data ? '正在核对读数' : !at ? '在线，等待本次连接的首报' :
      expired ? '读数已过期' : '已收到本次连接的有效样本')
  return <div className={s.stack}>
    <div className={s.actions}>
      <strong className={s.grow}>代理采集 · {message}</strong>
      {observe && <Button onClick={() => refresh(n => n + 1)}>刷新读数</Button>}
      {allowed && <NodeLink to="telemetry" node={device.node.id} label="查看观测" />}
    </div>
    {!!at && <Details values={[
      ['来源', '节点代理 · HTTPS'], ['采样时间', new Date(at).toLocaleString('zh-CN')],
      ['接收时间', new Date(Math.max(...latest.map(r => r.receivedAt))).toLocaleString('zh-CN')],
      ['系统与架构', ['system','architecture'].map(k => rows.get(k)?.sampledAt === at ? display(rows.get(k)) : '等待上报').join(' / ')],
      ['CPU', metric(rows, 'cpu', at)], ['物理内存', metric(rows, 'memory', at)], ['系统盘', metric(rows, 'disk', at)],
    ]} />}
    <span className={s.muted}>每分钟采集一次，150 秒后过期。网络流量与服务状态不在本次采集范围。</span>
  </div>
}
