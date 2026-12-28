import { useState } from 'react'
import { Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerInventory, ContainerItem, ContainerLogCheck } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useNavigation } from '../../patterns/Navigation'
import { runtimeIssue, stamp, target } from './Common'
import s from '../../patterns/Fields.module.css'

type Scope = { client: Client; host: ContainerHost; item: ContainerItem }

// Log sources remain optional. Do not list, open or poll streams when a
// user reads a Docker report. An explicit check resamples the source under
// current grants and returns only bounded counters from the server.
export function LogCheck({ client, host, item }: Scope) {
  const { links } = useNavigation()
  const [sample, show] = useState<ContainerLogCheck>()
  const [missing, unavailable] = useState(false)
  const { busy, error, run } = useAction()
  if (import.meta.env.MODE !== 'complete' || !links.some(v => v.id === 'logs')) return null
  function inspect() {
    show(undefined)
    unavailable(false)
    void run(async () => {
      const live = await client.call('logSources', undefined)
      const allowed = live.items.filter(v => v.kind === 'container' && v.enabled && v.available && v.canFilter && v.target === host.targetId)
      const source = allowed.find(v => v.selector === item.id) ?? allowed.find(v => v.selector === 'name:' + item.name)
      if (!source) { unavailable(true); return }
      show(await client.call('containerLogCheck', {
        target: target(host), containerId: item.id, source: { id: source.id, revision: source.revision },
      }))
    })
  }
  return <div className={s.actions}>
    <Button loading={busy} onClick={inspect}>检查最近日志</Button>
    {missing && <span className={s.muted}>没有已启用且允许筛选的对应日志源。</span>}
    {error && <span className={s.problem}>无法核验日志，请检查来源和授权。</span>}
    {sample && <span className={sample.matched ? s.problem : s.muted}>
      {stamp(sample.observedAt)} · 样本 {sample.lines} 行 · 错误 {sample.errors} 行 · 警告 {sample.warnings} 行
      {sample.partial && ' · 仅统计受限样本'}
    </span>}
  </div>
}

const restartThreshold = 3
function advice(item: ContainerItem) {
  const notes: string[] = []
  if (item.health === 'unhealthy') notes.push('核对健康检查命令、超时和依赖服务。')
  if (item.state === 'restarting') notes.push('核对启动命令及依赖是否就绪，检查最近一次退出原因。')
  if (item.state === 'dead') notes.push('核对引擎错误及挂载状态，确认数据可恢复后再处置。')
  if (item.state === 'exited' && item.exitCode !== 0) notes.push('退出码 ' + item.exitCode + '，请核对退出时的日志和运行配置。')
  if (item.restartCount >= restartThreshold) notes.push('累计重启 ' + item.restartCount + ' 次，请核对最近启动时间和重启策略。')
  return notes.join(' ')
}

export default function EngineAdvice({ client, data }: { client: Client; data: ContainerInventory }) {
  const { containers, host, report } = data
  if (!report) return null
  const unhealthy = containers.filter(v => v.health === 'unhealthy').length
  const restarts = containers.filter(v => v.restartCount >= restartThreshold).length
  const affected = containers.filter(v => runtimeIssue(v) || v.restartCount >= restartThreshold)
  const missing = report.unavailable
  return <details>
    <summary>Engine 诊断 · {affected.length ? '需检查 ' + affected.length + ' 个容器' : missing.length ? '信息不完整' : '未发现运行异常'}</summary>
    <div className={s.note}>
      <div className={s.actions}>
        <Tag color={unhealthy ? 'error' : 'default'}>健康检查失败 {unhealthy} 个 · 上限 0</Tag>
        <Tag color={restarts ? 'warning' : 'default'}>累计重启至少 {restartThreshold} 次 {restarts} 个 · 上限 0</Tag>
      </div>
      {missing.includes('usage') && <div>未取得占用和引用计数。请恢复引擎的磁盘用量查询后重新诊断，再筛选回收对象。</div>}
      {missing.includes('version') && <div>引擎版本不可核验，请检查 Docker 接口版本和读取授权。</div>}
      {missing.includes('networks') && <div>网络列表不可核验，请先核对引擎的网络读取权限。</div>}
      {affected.map(item => <div className={s.row} key={item.id}>
        <div className={s.grow}><strong>{item.name}</strong> · {advice(item)}</div>
        <LogCheck key={report.observedAt} client={client} host={host} item={item} />
      </div>)}
    </div>
  </details>
}
