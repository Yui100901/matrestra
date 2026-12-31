import { useState } from 'react'
import { Button } from 'antd'
import type { Client } from '../../api/client'
import type { ConnectionPool } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'
import styles from './InstanceMetrics.module.css'

function Pool({ label, value }: { label: string; value: ConnectionPool }) {
  return <div>
    <strong>{label}连接池</strong>
    <div>使用中 {value.inUse} · 已打开 {value.open} · 上限 {value.limit}</div>
    <div className={s.muted}>累计等待 {value.waits} 次 · {value.waitSeconds.toFixed(3)} 秒</div>
  </div>
}

function uptime(seconds: number) {
  if (seconds < 60) return seconds + ' 秒'
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return minutes + ' 分钟'
  return Math.floor(minutes / 60) + ' 小时 ' + minutes % 60 + ' 分钟'
}

export default function InstanceMetrics({ client }: { client: Client }) {
  const [open, show] = useState(false)
  const { data, error, reload } = useRead(client, 'instanceMetrics', open)
  return <div>
    <div className={s.actions}>
      <Button aria-expanded={open} onClick={() => show(!open)}>{open ? '收起运行指标' : '查看运行指标'}</Button>
      {open && data && <Button type="text" onClick={reload}>刷新指标</Button>}
    </div>
    {open && (error ? <LoadState state="error" retry={reload} /> : !data ? <LoadState state="loading" /> :
      <section className={styles.metrics} aria-label="实例运行指标">
        <div className={s.actions}>
          <strong>整套安装 · 已运行 {uptime(data.uptimeSeconds)}</strong>
          <span className={s.muted}>采样于 {new Date(data.at).toLocaleString('zh-CN', { hour12: false })}</span>
        </div>
        <div className={styles.pools}>
          <Pool label="读" value={data.reads} />
          <Pool label="写" value={data.writes} />
        </div>
        <div>设备交互 · 处理中 {data.devices.active} · 成功 {data.devices.accepted} · 拒绝 {data.devices.rejected}
          {' · '}暂不可用 {data.devices.unavailable} · 内部错误 {data.devices.failed}</div>
        <div>堆内存 {(data.heapBytes / 1048576).toFixed(1)} MiB · Go 协程 {data.goroutines} · 未提交的写事务 {data.failedWrites}</div>
        <div className={s.muted}>累计值从本次启动计算。未提交的写事务包括业务拒绝和取消。Prometheus 采集{data.scrapeEnabled ? '已启用' : '未启用'}。</div>
      </section>)}
  </div>
}
