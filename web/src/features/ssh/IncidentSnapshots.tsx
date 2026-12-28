import { useState } from 'react'
import { Alert, Button, Input, Pagination, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { SSHIncidentContainer, SSHMetrics } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { Panel } from '../../ui'
import { bytes } from './ServerInfo'
import s from '../../patterns/Fields.module.css'

const notes: Record<string, string> = {
  process_limit: '进程数量过多，排名只覆盖部分进程',
  process_partial: '部分进程在采集时无法读取',
  port_limit: '监听记录过多，仅展示部分端口',
  port_partial: '部分本地网络表无法读取',
  owner_partial: '部分监听端口缺少进程归属',
}

function address(host: string, port: number) {
  return (host.includes(':') ? '[' + host + ']' : host) + ':' + port
}

const short = (name: string) => name.length > 42 ? name.slice(0, 28) + '…' + name.slice(-12) : name

export default function IncidentSnapshots({ client, data, refresh }: { client: Client; data: SSHMetrics; refresh: () => void }) {
  const { busy, run, error } = useAction()
  const [id, select] = useState('')
  const [query, change] = useState('')
  const [selected, show] = useState<'cpu' | 'memory' | 'ports' | 'docker'>('cpu')
  const [index, turn] = useState(1)
  const history = data.inspections.incidents ?? []
  const item = history.find(v => v.id === id) ?? history[0]
  const match = (...values: (string | number | undefined)[]) => values.join(' ').toLowerCase().includes(query.trim().toLowerCase())
  const docker = item?.docker
  const view = selected === 'docker' && !docker ? 'ports' : selected
  const byPID = new Map<number, SSHIncidentContainer>()
  for (const container of docker?.items ?? []) for (const pid of container.pids) byPID.set(pid, container)
  const ports = item?.ports.filter(p => {
    const owner = byPID.get(p.pid ?? 0)
    return match(p.protocol, p.address, p.port, p.pid, p.process, p.unit, owner?.name, owner?.id)
  }) ?? []
  const processes = view === 'cpu' || view === 'memory' ? item?.[view].filter(p =>
    match(p.pid, p.name, p.unit, byPID.get(p.pid)?.name, byPID.get(p.pid)?.id)) ?? [] : []
  const mappings = docker?.items.flatMap(c => c.ports.map(p => ({ c, p }))) ?? []
  const visible = mappings.filter(({ c, p }) => match(c.name, c.id, p.address, p.public, p.private, p.protocol))
  const count = view === 'docker' ? visible.length : view === 'ports' ? ports.length : processes.length
  const page = Math.min(index, Math.max(1, Math.ceil(count / 20)))
  function switchView(value: typeof selected) { turn(1); show(value) }
  const server = data.settings.target.nodeId
  const containerLink = (c: SSHIncidentContainer) => docker && <PageLink to="servers" newTab
    params={{ server, tab: 'containers', container: c.id, containerRevision: String(docker.revision) }}
    label={short(c.name || '容器') + ' · ' + c.id.slice(0, 12)} />
  const runtime = (pid?: number, unit?: string) => {
    const c = byPID.get(pid ?? 0)
    if (c) return containerLink(c)
    if (unit?.endsWith('.service')) return <PageLink to="servers" newTab params={{ server, tab: 'systemd', unit }} label={short(unit)} />
    return <span className={s.muted}>归属未知</span>
  }
  if (!data.inspections.canInspect) return null
  return <Panel title="进程与监听端口" extra={<Button loading={busy} onClick={() => void run(async () => {
    const result = await client.call('sshIncident', data.settings.target)
    select(result.id)
    turn(1)
    change('')
    refresh()
  })}>采集现场</Button>}>
    <div className={s.stack}>
      <div className={s.muted}>按需采集 Linux 进程的 CPU 与常驻内存前 20 名、TCP 监听及 UDP 绑定端口。保留最近 20 次，不读取命令行参数或环境变量。</div>
      {!item && <span>暂无现场快照。资源趋势只包含汇总读数，需在异常发生时采集现场。</span>}
      {error && <Alert type="error" title={error} />}
      {item && <>
        <div className={s.actions}>
          <Select aria-label="现场快照" className={s.grow} value={item.id} onChange={id => { select(id); turn(1) }} options={history.map((v, index) => ({
            value: v.id, label: (index === 0 ? '最新 · ' : '') + new Date(v.createdAt).toLocaleString() +
              (v.status === 'failed' ? ' · 失败' : v.status === 'partial' ? ' · 部分缺失' : ''),
          }))} />
          {item.status !== 'failed' && <span>采样 {item.intervalMs} ms</span>}
        </div>
        {item.status === 'failed' ? <Alert type="warning" title="本次未取得有效记录，请检查 Linux 主机上的 Python 3、/proc 读取权限及 SSH 连接。" /> : <>
          {!!item.notes.length && <Alert type="warning" title={item.notes.map(v => notes[v] ?? '采集不完整').join('、')} />}
          <div className={s.actions}>
            {(['cpu', 'memory', 'ports'] as const).map(v => <Button key={v} type={view === v ? 'primary' : 'default'}
              onClick={() => switchView(v)}>{v === 'cpu' ? 'CPU' : v === 'memory' ? '常驻内存' : '监听端口'} · {item[v].length}</Button>)}
            {docker && <Button type={view === 'docker' ? 'primary' : 'default'} onClick={() => switchView('docker')}>
              Docker 端口 · {docker.status === 'unavailable' ? '未知' : mappings.length}</Button>}
            <Input className={s.grow} value={query} allowClear aria-label="筛选现场记录" placeholder="进程、PID、服务、容器或端口" onChange={e => { change(e.target.value); turn(1) }} />
          </div>
          {docker && <div className={s.muted}>Docker 引擎 · {new Date(docker.observedAt).toLocaleString()} · {
            docker.status === 'unavailable' ? '未取得容器清单，归属和端口配置未知' : docker.limited ? '已达清单上限，部分记录未展示' :
              docker.status === 'partial' ? '部分引擎记录无法核实' : '按 cgroup 完整容器 ID 核对进程归属'}</div>}
          {view === 'docker' ? <>
            <div className={s.muted}>容器端口来自引擎配置，发布端口不代表主机已有进程监听。打开容器时会核对当前清单。</div>
            {visible.slice((page - 1) * 20, page * 20).map(({ c, p }, i) => <div key={i} className={s.row}>
              <div className={s.grow}><strong>容器 {p.private}/{p.protocol}</strong> · {
                p.public ? '主机 ' + address(p.address || '地址未知', p.public) : '仅暴露，未发布'}</div>
              {containerLink(c)}
            </div>)}
          </> : view === 'ports' ? <>
            <small className={s.muted}>主机 /proc 实测的 TCP 监听和 UDP 绑定，按套接字核对进程。</small>
            {ports.slice((page - 1) * 20, page * 20).map((p, i) => <div key={i} className={s.row}>
              <div className={s.grow}>
                <Tag>{p.protocol.toUpperCase()}</Tag><strong>{address(p.address, p.port)}</strong>
                <div className={s.code}>{p.pid ? p.process + ' · PID ' + p.pid : '归属进程未知'}</div>
              </div>
              {!!p.pid && runtime(p.pid, p.unit)}
            </div>)}
          </> : <>
            <small className={s.muted}>CPU 以单核 100% 计。多线程总占用可超过 100%。</small>
            {processes.map(p => <div key={p.pid} className={s.row}>
              <div className={s.grow}><strong>{p.name}</strong> · PID {p.pid}</div>
              {runtime(p.pid, p.unit)}
              <span>CPU {p.cpu.toFixed(1)}% · RSS {bytes(p.rss)}</span>
            </div>)}
          </>}
          {count > 20 && <Pagination current={page} pageSize={20} total={count} onChange={turn} showSizeChanger={false} />}
          {!count && (view !== 'docker' || docker?.status !== 'unavailable') &&
            <span>{view === 'docker' && !query ? '本次清单没有可核实的端口配置。' : '没有匹配的记录。'}</span>}
        </>}
      </>}
    </div>
  </Panel>
}
