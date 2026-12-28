import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { SSHMetrics } from '../../api/generated'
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

export default function IncidentSnapshots({ client, data, refresh }: { client: Client; data: SSHMetrics; refresh: () => void }) {
  const { busy, run, error } = useAction()
  const [id, select] = useState('')
  const [query, change] = useState('')
  const [view, show] = useState<'cpu' | 'memory' | 'ports'>('cpu')
  const history = data.inspections.incidents ?? []
  const item = history.find(v => v.id === id) ?? history[0]
  const match = (...values: (string | number | undefined)[]) => values.join(' ').toLowerCase().includes(query.trim().toLowerCase())
  const ports = item?.ports.filter(p => match(p.protocol, p.address, p.port, p.pid, p.process, p.unit)) ?? []
  const processes = view !== 'ports' ? item?.[view].filter(p => match(p.pid, p.name, p.unit)) ?? [] : []
  if (!data.inspections.canInspect) return null
  return <Panel title="进程与监听端口" extra={<Button loading={busy} onClick={() => void run(async () => {
    const result = await client.call('sshIncident', data.settings.target)
    select(result.id)
    change('')
    refresh()
  })}>采集现场</Button>}>
    <div className={s.stack}>
      <div className={s.muted}>按需采集 Linux 进程的 CPU 与常驻内存前 20 名、TCP 监听及 UDP 绑定端口。保留最近 20 次，不读取命令行参数或环境变量。</div>
      {!item && <span>暂无现场快照。资源趋势只包含汇总读数，需在异常发生时采集现场。</span>}
      {error && <Alert type="error" title={error} />}
      {item && <>
        <div className={s.actions}>
          <Select aria-label="现场快照" className={s.grow} value={item.id} onChange={select} options={history.map((v, index) => ({
            value: v.id, label: (index === 0 ? '最新 · ' : '') + new Date(v.createdAt).toLocaleString() +
              (v.status === 'failed' ? ' · 失败' : v.status === 'partial' ? ' · 部分缺失' : ''),
          }))} />
          {item.status !== 'failed' && <span>采样 {item.intervalMs} ms</span>}
        </div>
        {item.status === 'failed' ? <Alert type="warning" title="本次未取得有效记录，请检查 Linux 主机上的 Python 3、/proc 读取权限及 SSH 连接。" /> : <>
          {!!item.notes.length && <Alert type="warning" title={item.notes.map(v => notes[v] ?? '采集不完整').join('、')} />}
          <div className={s.actions}>
            {(['cpu', 'memory', 'ports'] as const).map(v => <Button key={v} type={view === v ? 'primary' : 'default'}
              onClick={() => show(v)}>{v === 'cpu' ? 'CPU' : v === 'memory' ? '常驻内存' : '监听端口'} · {item[v].length}</Button>)}
            <Input className={s.grow} value={query} allowClear aria-label="筛选现场记录" placeholder="进程、PID、服务或端口" onChange={e => change(e.target.value)} />
          </div>
          {view === 'ports' ? ports.map((p, i) => <div key={i} className={s.row}>
            <div className={s.grow}>
              <Tag>{p.protocol.toUpperCase()}</Tag><strong>{p.address.includes(':') ? '[' + p.address + ']' : p.address}:{p.port}</strong>
              <div className={s.code}>{p.pid ? p.process + ' · PID ' + p.pid : '归属进程未知'}{p.unit && ' · ' + p.unit}</div>
            </div>
          </div>) : <>
            <small className={s.muted}>CPU 以单核 100% 计。多线程总占用可超过 100%。</small>
            {processes.map(p => <div key={p.pid} className={s.row}>
              <div className={s.grow}><strong>{p.name}</strong> · PID {p.pid}{p.unit && <div className={s.code}>{p.unit}</div>}</div>
              <span>CPU {p.cpu.toFixed(1)}% · RSS {bytes(p.rss)}</span>
            </div>)}
          </>}
          {!(view === 'ports' ? ports.length : processes.length) && <span>没有匹配的记录。</span>}
        </>}
      </>}
    </div>
  </Panel>
}
