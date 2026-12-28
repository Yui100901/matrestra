import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Modal, Select, Tag } from 'antd'
import type { SSHInspectionRequest, SSHInspectionSnapshot, SSHMetrics, SSHServerSample } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { Panel } from '../../ui'
import { bytes } from './ServerInfo'
import s from '../../patterns/Fields.module.css'

type Row = { id: string; name: string; data: SSHMetrics }
type Props = { client: Client; rows: Row[]; refresh: () => void }
type Dialog = { action: string; rows: Row[]; title: string; snapshotId?: string }
const time = (n?: number) => n ? new Date(n).toLocaleString() : '未知'
const fieldTime = (t: number) => new Date(t - new Date(t).getTimezoneOffset() * 60000).toISOString().slice(0, 16)
const status: Record<string, string> = { running: '采集中', ready: '采样完成', partial: '部分缺失', timeout: '超时', unreachable: '连接失败', authentication_failed: '认证失败' }

function facts(sample?: SSHServerSample | null): Record<string, string | undefined> {
  return {
    系统: sample?.system, 内核: sample?.kernel, 架构: sample?.arch, 处理器: sample?.cpuModel,
    核数: sample?.cpus?.toString(), 内存: sample?.memoryBytes?.toString(),
    ...Object.fromEntries((sample?.disks ?? []).map(d => ['挂载 ' + d.mount, d.totalBytes.toString()])),
  }
}

function differences(current: SSHInspectionSnapshot, previous?: SSHInspectionSnapshot) {
  const value = facts(current.sample), prior = facts(previous?.sample), baseline = facts(current.baseline)
  const format = (k: string, text?: string) => text == null ? '未知' : k === '内存' || k.startsWith('挂载 ') ? bytes(Number(text)) : text
  return [...new Set([...Object.keys(value), ...Object.keys(prior), ...Object.keys(baseline)])].map(k => ({
    key: k, value: format(k, value[k]), previous: format(k, prior[k]), baseline: format(k, baseline[k]),
    unknown: !value[k] || !!current.baseline && !baseline[k], drift: !!value[k] && !!baseline[k] && value[k] !== baseline[k],
    changed: !!value[k] && !!prior[k] && value[k] !== prior[k],
  }))
}

function exportReport(rows: Row[], id: string) {
  const results = rows.flatMap(r => r.data.inspections.history.filter(v => v.id === id).map(v => ({ server: r.name, nodeId: r.id, ...v })))
  const a = document.createElement('a')
  a.download = 'inspection-' + id + '.json'
  a.href = URL.createObjectURL(new Blob([JSON.stringify(results, null, 2)], { type: 'application/json' }))
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

function TargetDialog({ client, dialog: d, close, refresh }: Pick<Props,'client'|'refresh'> & { dialog: Dialog; close: () => void }) {
  const { run, error, busy } = useAction()
  const [from, start] = useState(() => fieldTime(Date.now()))
  const [to, end] = useState(() => fieldTime(Date.now() + 3600000))
  const [description, explain] = useState('')
  const [hours, cadence] = useState(24)
  const startsAt = new Date(from).getTime(), endsAt = new Date(to).getTime()
  const maintenance = d.action === 'maintenance'
  const schedule = d.action === 'schedule'
  const invalid = maintenance && (!(startsAt > 0 && endsAt > startsAt && endsAt > Date.now()) || !description.trim()) ||
    schedule && hours > 0 && d.rows.some(r => !r.data.settings.enabled || !r.data.nextAt)
  return <Modal open title={d.title} onCancel={close} cancelText="取消" okText="确认" confirmLoading={busy}
    okButtonProps={{ disabled: invalid }} onOk={() => void run(async () => {
      const input: SSHInspectionRequest = {
        action: d.action,
        targets: d.rows.map(r => ({ target: r.data.settings.target, revision: r.data.inspections.revision, snapshotId: d.snapshotId })),
        ...(maintenance ? { startsAt, endsAt, reason: description.trim() } : {}),
        ...(schedule ? { intervalHours: hours } : {}),
      }
      await client.call('sshInspection', input)
      close()
      refresh()
    })}>
    <div className={s.stack}>
      <div>涉及 {d.rows.length} 台服务器 · {d.rows.map(r => r.name).join('、')}</div>
      {maintenance && <>
        <label>开始时间<Input type="datetime-local" value={from} onChange={e => start(e.target.value)} /></label>
        <label>结束时间<Input type="datetime-local" value={to} onChange={e => end(e.target.value)} /></label>
        <label>维护原因<Input value={description} onChange={e => explain(e.target.value)} maxLength={160} /></label>
        <Alert type="info" title="维护期间照常采集，暂停这批服务器的资源阈值触发及恢复判定。服务探测和运维任务不受影响。" />
        {invalid && <span className={s.problem}>请填写原因，结束时间需晚于当前时间及开始时间。</span>}
      </>}
      {schedule && <>
        <label>自动盘点间隔（小时） <InputNumber min={0} max={8760} precision={0} value={hours} onChange={v => cadence(v ?? 0)} /></label>
        <span>使用到期后的第一条定时采样生成报告，设为 0 停用。每台保留最近 12 份。</span>
        {invalid && <Alert type="warning" title="请先为全部目标启用定时采集。" />}
      </>}
      {d.action === 'baseline' && <span>从这份快照固定系统、内核、架构、CPU、内存与挂载容量。后续报告按此核对，历史报告保持不变。</span>}
      {error && <Alert type="error" title={error} />}
    </div>
  </Modal>
}

export default function Inspections({ client, rows, refresh }: Props) {
  const { run, error, busy } = useAction()
  const [dialog, edit] = useState<Dialog>()
  const [selected, choose] = useState('')
  const [changed, filter] = useState(false)
  const [progress, update] = useState(0)
  const manage = rows.every(v => v.data.canManage)
  const canCollect = rows.every(v => v.data.canCollect && v.data.collection?.status !== 'running')
  const reports = [...new Map(rows.flatMap(r => r.data.inspections.history).map(h => [h.id, h])).values()]
    .sort((a, b) => b.createdAt - a.createdAt)
  const report = reports.find(v => v.id === selected) ?? reports[0]
  const now = Date.now()
  const pending = rows.filter(r => {
    const m = r.data.inspections.maintenance
    return m && !m.endedAt && m.endsAt > now
  })
  const create = () => void run(async () => {
    const targets: SSHInspectionRequest['targets'] = []
    update(0)
    try {
      for (let i = 0; i < rows.length; i += 3) {
        const batch = await Promise.all(rows.slice(i, i + 3).map(async r => {
          const target = r.data.settings.target
          const { attemptedAt } = await client.call('sshCollect', target)
          return { target, revision: r.data.inspections.revision, attemptedAt }
        }))
        targets.push(...batch)
        update(targets.length)
      }
      const saved = await client.call('sshInspection', { action: 'record', targets })
      choose(saved.id)
    } finally { refresh() }
  })
  return <Panel title="巡检与维护">
    <div className={s.stack}>
      <div className={s.actions}>
        <Button type="primary" disabled={!canCollect} loading={busy} onClick={create}>
          {busy ? '正在采集 ' + progress + '/' + rows.length : rows.length > 1 ? '批量巡检' : '采集快照'}
        </Button>
        {manage && <>
          <Button onClick={() => edit({ action: 'schedule', rows, title: '定时盘点' })}>定时盘点</Button>
          <Button disabled={!!pending.length} onClick={() => edit({ action: 'maintenance', rows, title: '安排维护窗口' })}>安排维护窗口</Button>
          {!!pending.length && <Button onClick={() => edit({ action: 'end', rows: pending, title: '结束或取消维护窗口' })}>结束维护</Button>}
        </>}
      </div>
      {error && <Alert type="error" title={error} description="未生成本次报告，请刷新后核对目标状态。" />}
      {rows.map(r => {
        const v = r.data.inspections, m = v.maintenance
        return <div key={r.id} className={s.row}>
          <div className={s.grow}>
            <strong>{r.name}</strong> · {v.intervalHours ? '每 ' + v.intervalHours + ' 小时盘点' + (r.data.nextAt ? ' · 下次自 ' + time(v.nextAt) + ' 起' : ' · 定时采集已暂停') : '手动盘点'}
            <div className={s.muted}>{v.baseline ? '基线快照 ' + time(v.baseline.collection.sampledAt) : '尚未设置基线'}</div>
            {m && <div><Tag>{m.endedAt || m.endsAt <= now ? '维护已结束' : m.startsAt <= now ? '维护中' : '计划维护'}</Tag>
              {time(m.startsAt)} 至 {time(m.endedAt || m.endsAt)} · {m.reason}</div>}
          </div>
          {r.data.canManage && v.baseline && <Button onClick={() => edit({ action: 'clear_baseline', rows: [r], title: '清除当前基线' })}>清除基线</Button>}
        </div>
      })}
      {!report ? <span className={s.muted}>采集快照后，可核对配置变化、固定基线并导出报告。</span> : <>
        <div className={s.actions}>
          <Select aria-label="巡检报告" className={s.grow} value={report.id} onChange={choose} options={reports.map(h => ({
            value: h.id, label: time(h.createdAt) + (h.scheduled ? ' · 定时' : ' · 手动') + ' · ' + h.id.slice(0, 6),
          }))} />
          <Checkbox checked={changed} onChange={e => filter(e.target.checked)}>仅差异及未知</Checkbox>
          <Button onClick={() => exportReport(rows, report.id)}>导出当前可见报告</Button>
        </div>
        {rows.map(r => {
          const history = r.data.inspections.history
          const index = history.findIndex(h => h.id === report.id)
          const h = history[index]
          if (!h) return null
          const fields = differences(h, history.slice(index + 1).find(item => !!item.sample))
          const shown = fields.filter(k => !changed || k.drift || k.changed || k.unknown)
          return <details key={r.id}>
            <summary>{r.name} · {status[h.collection.status] ?? '采集失败'} · {fields.filter(k => k.drift).length} 项偏离 · {fields.filter(k => k.changed).length} 项变更</summary>
            <div className={s.actions}>
              <span>采样 {time(h.collection.attemptedAt)} · {h.baselineId ? '基线 ' + h.baselineId.slice(0, 6) : '当时未设基线'}</span>
              {h.sample && r.data.canManage && r.data.inspections.baseline?.id !== h.id && <Button
                onClick={() => edit({ action: 'baseline', rows: [r], title: '设为配置基线', snapshotId: h.id })}>设为基线</Button>}
            </div>
            {!h.sample ? <div className={s.problem}>本次未取得有效样本。</div> : shown.map(k => <div key={k.key} className={s.row}>
              <div className={s.grow}>
                <strong>{k.key}</strong> · {k.value}
                {k.drift && <Tag color="red">偏离基线</Tag>}{k.changed && <Tag color="orange">较上次变更</Tag>}
                <div className={s.muted}>上次 {k.previous}{h.baselineId && ' · 基线 ' + k.baseline}</div>
              </div>
            </div>)}
            {h.sample && !shown.length && '没有差异或未知项。'}
          </details>
        })}
      </>}
      {dialog && <TargetDialog dialog={dialog} close={() => edit(undefined)} client={client} refresh={refresh} />}
    </div>
  </Panel>
}
