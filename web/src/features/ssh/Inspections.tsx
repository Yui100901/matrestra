import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Modal, Select, Tag } from 'antd'
import type { SSHInspectionRequest, SSHInspectionSnapshot, SSHMaintenanceImpact, SSHMetrics, SSHServerSample } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Panel } from '../../ui'
import { bytes } from './ServerInfo'
import MaintenanceDelivery from './MaintenanceDelivery'
import s from '../../patterns/Fields.module.css'

type Row = { id: string; name: string; data: SSHMetrics }
type Props = { client: Client; rows: Row[]; refresh: () => void; referenceId?: string }
type Dialog = { action: string; rows: Row[]; title: string; snapshotId?: string }
const time = (n?: number) => n ? new Date(n).toLocaleString() : '未知'
const fieldTime = (t: number) => new Date(t - new Date(t).getTimezoneOffset() * 60000).toISOString().slice(0, 16)
const status: Record<string, string> = { running: '采集中', ready: '采样完成', partial: '部分缺失', timeout: '超时', unreachable: '连接失败', authentication_failed: '认证失败' }
export const fieldNames: Record<string, string> = { system: '系统', kernel: '内核', arch: '架构', cpuModel: '处理器', cpus: '核数', memoryBytes: '内存',
  swapBytes: '交换空间', cgroup: 'cgroup', docker: 'Docker 软件包', compose: 'Compose 软件包', disks: '挂载容量' }
const approved = (key: string, fields?: string[]) => !fields?.length || fields.some(v => v === 'disks' ? key.startsWith('挂载 ') : key === fieldNames[v])

export function facts(sample?: SSHServerSample | null): Record<string, string | undefined> {
  return {
    系统: sample?.system, 内核: sample?.kernel, 架构: sample?.arch, 处理器: sample?.cpuModel,
    核数: sample?.cpus?.toString(), 内存: sample?.memoryBytes?.toString(),
    交换空间: sample?.swapBytes?.toString(), cgroup: sample?.cgroup, 'Docker 软件包': sample?.docker, 'Compose 软件包': sample?.compose,
    ...Object.fromEntries((sample?.disks ?? []).map(d => ['挂载 ' + d.mount, d.totalBytes.toString()])),
  }
}

export function differences(current: SSHInspectionSnapshot, earlier: SSHInspectionSnapshot[], reference?: SSHInspectionSnapshot) {
  const value = facts(current.sample), prior = facts(), expected = current.baseline ?? reference?.sample
  const baseline = facts(expected)
  const driftSince: Record<string, number> = {}
  const known = new Set<string>()
  const history = earlier.map(row => ({ row, fields: facts(row.sample) }))
  for (const { row, fields } of history) {
    if (!row.sample) continue
    // A partial reading for one fact cannot erase an earlier valid value.
    for (const [key, text] of Object.entries(fields)) {
      if (text && !prior[key]) prior[key] = text
    }
  }
  if (current.baselineId) for (const { row, fields } of history) {
    if (row.baselineId !== current.baselineId) break
    if (!row.sample) continue
    const priorBaseline = facts(row.baseline)
    for (const [key, text] of Object.entries(fields)) {
      if (!text || known.has(key)) continue
      if (!approved(key, row.baselineFields) || priorBaseline[key] !== baseline[key] || text === baseline[key]) known.add(key)
      else driftSince[key] = row.collection.sampledAt ?? row.createdAt
    }
  }
  const format = (k: string, text?: string) => text == null ? '未知' : k === '内存' || k === '交换空间' || k.startsWith('挂载 ') ? bytes(Number(text)) : text
  return [...new Set([...Object.keys(value), ...Object.keys(prior), ...Object.keys(baseline)])].map(k => ({
    key: k, value: format(k, value[k]), previous: format(k, prior[k]), baseline: approved(k, current.baselineFields) ? format(k, baseline[k]) : '未纳入',
    unknown: approved(k, current.baselineFields) && (!value[k] || !!expected && !baseline[k]),
    drift: approved(k, current.baselineFields) && !!value[k] && !!baseline[k] && value[k] !== baseline[k],
    since: current.baselineId && approved(k, current.baselineFields) && !!value[k] && !!baseline[k] && value[k] !== baseline[k]
      ? driftSince[k] ?? current.collection.sampledAt ?? current.createdAt : undefined,
    changed: !!value[k] && !!prior[k] && value[k] !== prior[k],
  }))
}

function exportReport(results: { server: string; nodeId: string; fields: ReturnType<typeof differences> }[], id: string) {
  const a = document.createElement('a')
  a.download = 'inspection-' + id + '.json'
  a.href = URL.createObjectURL(new Blob([JSON.stringify(results, null, 2)], { type: 'application/json' }))
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

const healthNames: Record<string, string> = { healthy: '正常', offline: '不可达', unhealthy: '异常', unavailable: '不可用' }

function MaintenanceEvidence({ impact, rows }: { impact: SSHMaintenanceImpact; rows: Row[] }) {
  const { links } = useNavigation()
  const active = impact.tasks?.filter(v => v.status !== 'scheduled') ?? []
  const plans = impact.tasks?.filter(v => v.status === 'scheduled') ?? []
  const conflicts = plans.filter(v => v.windowAt)
  const services = [...new Map(impact.items.map(v => [v.target.id, v])).values()]
  return <>
    {!!services.length && <div>
      <strong>其他可见探测位置</strong>
      <div className={s.muted}>已排除本次维护的 SSH 目标。停用定时探测或样本超过 90 秒时显示未知。网址可能与维护服务器位于同一主机，探测正常也不能保证服务可用。</div>
      {services.map(v => <div key={v.target.id}>
        <strong>{v.name}</strong>
        {!v.alternatives?.length ? <span className={s.muted}> · 未找到其他可见位置</span> :
          v.alternatives.map((a, i) => <div className={s.row} key={i}>
            <span className={s.grow}>{a.label} · {a.source.toUpperCase()}
              <span className={s.muted}> · {a.checkedAt ? time(a.checkedAt) : '暂无样本'}</span>
            </span>
            <Tag color={a.health === 'healthy' ? 'green' : a.health === 'unknown' ? 'default' : 'orange'}>
              {healthNames[a.health] ?? '未知'}
            </Tag>
          </div>)}
      </div>)}
    </div>}
    {!!impact.delivery?.length && <MaintenanceDelivery items={impact.delivery} rows={rows} />}
    {impact.opsChecked && <>
      {(!!conflicts.length || !!active.length) && <Alert type="warning"
        title={'当前有 ' + new Set(active.map(v => v.id)).size + ' 个任务涉及所选目标，维护窗口内有 ' + conflicts.length + ' 个计划到期。'} />}
      <details open={!!conflicts.length || !!active.length}>
        <summary>关联运维任务与计划</summary>
        <div className={s.muted}>仅核对本人可见且接入版本一致的任务。正在运行的任务可能在维护前结束，定时计划仅列出窗口内首次执行时间。</div>
        {[...active, ...conflicts, ...plans.filter(v => !v.windowAt)].map(v => <div key={v.id + v.status} className={s.row}>
          <div className={s.grow}>{v.name} · {v.servers.map(id => rows.find(row => row.id === id)?.name).join('、')}
            <div className={v.windowAt || v.status !== 'scheduled' ? s.problem : s.muted}>
              {v.status === 'scheduled' ? (v.windowAt ? '窗口内首次执行 ' : '下次执行 ') + time(v.windowAt ?? v.at)
                : (v.status === 'inflight' ? '执行中' : '等待执行') + ' · 任务开始于 ' + time(v.at)}
            </div>
          </div>
          {links.some(link => link.id === 'ops') && <PageLink to="ops" newTab
            params={v.status === 'scheduled' ? { plan: v.id } : { run: v.id }} label={v.status === 'scheduled' ? '查看方案' : '查看任务'} />}
        </div>)}
        {!active.length && !plans.length && <span className={s.muted}>未找到关联任务或计划。</span>}
      </details>
    </>}
  </>
}

function TargetDialog({ client, dialog: d, close, refresh }: Pick<Props,'client'|'refresh'> & { dialog: Dialog; close: () => void }) {
  const { run, error, busy } = useAction()
  const [from, start] = useState(() => fieldTime(Date.now()))
  const [to, end] = useState(() => fieldTime(Date.now() + 3600000))
  const [description, explain] = useState('')
  const initial = d.rows[0]!.data.inspections
  const [minutes, unit] = useState(!!initial.intervalMinutes)
  const [interval, cadence] = useState(initial.intervalMinutes || initial.intervalHours || 24)
  const [services, pick] = useState<string[]>([])
  const [reference, select] = useState('')
  const [fields, include] = useState(Object.keys(fieldNames))
  const startsAt = new Date(from).getTime(), endsAt = new Date(to).getTime()
  const maintenance = d.action === 'maintenance'
  const schedule = d.action === 'schedule'
  const targets = d.rows.map(r => ({ target: r.data.settings.target, revision: r.data.inspections.revision, snapshotId: d.snapshotId }))
  const validWindow = startsAt > 0 && endsAt > startsAt && endsAt > Date.now()
  const impact = useQuery(client, 'sshMaintenanceImpact', { action: 'maintenance', targets, startsAt, endsAt }, maintenance && validWindow)
  const references = d.rows.filter(r => r.data.inspections.history.some(v => v.id === d.snapshotId && v.sample))
  const available = impact.data?.items ?? []
  const selected = available.filter(v => v.canManage && services.includes(JSON.stringify(v.target)))
  const tooFrequent = schedule && interval > 0 && d.rows.some(r => r.data.settings.intervalSeconds > interval * (minutes ? 60 : 3600))
  const invalid = maintenance && (!validWindow || !description.trim() || !impact.data && !impact.error || services.length !== selected.length) ||
    schedule && interval > 0 && (tooFrequent || d.rows.some(r => !r.data.settings.enabled || !r.data.nextAt)) ||
    d.action === 'baseline' && (!fields.length || !reference && references.length < targets.length)
  return <Modal open title={d.title} onCancel={close} cancelText="取消" okText="确认" confirmLoading={busy}
    okButtonProps={{ disabled: invalid }} onOk={() => void run(async () => {
      const input: SSHInspectionRequest = {
        action: d.action,
        targets: targets.map(t => ({ ...t, services: selected.filter(v => v.serverId === t.target.nodeId).map(v => v.target) })),
        ...(maintenance ? { startsAt, endsAt, reason: description.trim() } : {}),
        ...(schedule ? minutes ? { intervalMinutes: interval } : { intervalHours: interval } : {}),
        ...(d.action === 'baseline' ? { referenceId: reference, fields } : {}),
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
        <Alert type="info" title="暂停所选服务器的资源告警及恢复判定。采集、服务探测和运维任务照常运行。" />
        {impact.data && <MaintenanceEvidence impact={impact.data} rows={d.rows} />}
        {validWindow && <Button size="small" disabled={!impact.data && !impact.error} onClick={impact.reload}>重新核对维护影响</Button>}
        <div><strong>同时静默关联服务通知 · 已选 {selected.length}</strong>
          <div className={s.muted}>仅限当前 SSH 接入关联的指定探测地址。服务、接入或授权变化后不再沿用。</div>
          {impact.error ? <span className={s.problem}>{impact.error} 无法核对关联服务和作业。确认后仅维护服务器资源。</span> :
            !validWindow ? null : !impact.data ? '正在核对维护影响…' : !available.length ? '未找到可见的 SSH 探测地址。' :
              available.map(v => {
                const key = JSON.stringify(v.target)
                return <div className={s.row} key={key}>
                  <Checkbox disabled={!v.canManage} checked={services.includes(key)}
                    onChange={e => pick(e.target.checked ? [...services, key] : services.filter(k => k !== key))}>
                    {v.name} · {v.address} · {d.rows.find(r => r.id === v.serverId)?.name}{!v.canManage && '（只读）'}
                  </Checkbox>
                </div>
              })}
        </div>
        {validWindow && (impact.data || impact.error) && services.length !== selected.length &&
          <Button onClick={() => pick([])}>已选地址发生变化，清空并重新选择</Button>}
        {(!validWindow || !description.trim()) && <span className={s.problem}>请填写原因，结束时间需晚于当前时间及开始时间。</span>}
      </>}
      {schedule && <>
        <div className={s.actions}>
          <label>自动盘点间隔 <InputNumber min={0} max={minutes ? 10080 : 8760} precision={0} value={interval} onChange={v => cadence(v ?? 0)} /></label>
          <Select aria-label="盘点间隔单位" value={minutes ? 'minute' : 'hour'} onChange={v => {
            unit(v === 'minute')
            cadence(Math.min(interval, v === 'minute' ? 10080 : 8760))
          }} options={[{ value: 'minute', label: '分钟' }, { value: 'hour', label: '小时' }]} />
        </div>
        <span>使用到期后的第一条定时采样生成报告，设为 0 停用。每台保留最近 12 份。</span>
        {invalid && <Alert type="warning" title={tooFrequent ? '盘点间隔不能短于任一目标的定时采样间隔。' : '请先为全部目标启用定时采集。'} />}
      </>}
      {d.action === 'baseline' && <>
        {d.rows.length > 1 && <div className={s.field}>配置来源
          <Select aria-label="基线参考服务器" value={reference} onChange={select}
            options={[{ value: '', label: '各自使用本机样本' }, ...references.map(r => ({ value: r.id, label: '统一参照 ' + r.name }))]} />
          {reference && <span className={s.muted}>所选配置将写入全部目标的基线，目标服务器的监控查看者可以看到这些值。</span>}
          {!reference && references.length < targets.length && <span className={s.problem}>部分目标缺少有效样本，请选择参考服务器。</span>}
        </div>}
        <div>只固定选中的配置项。后续报告按此核对，历史报告保持不变。</div>
        <div className={s.actions}>{Object.entries(fieldNames).map(([key, label]) => <Checkbox key={key} checked={fields.includes(key)}
          onChange={e => include(e.target.checked ? [...fields, key] : fields.filter(k => k !== key))}>{label}</Checkbox>)}</div>
        {!fields.length && <span className={s.problem}>请至少选中一项配置。</span>}
      </>}
      {error && <Alert type="error" title={error} />}
    </div>
  </Modal>
}

export default function Inspections({ client, rows, refresh, referenceId }: Props) {
  const { run, error, busy } = useAction()
  const [dialog, edit] = useState<Dialog>()
  const [selected, choose] = useState('')
  const [changed, filter] = useState(false)
  const [result, restrict] = useState('all')
  const [search, find] = useState('')
  const [progress, update] = useState(0)
  const manage = rows.every(v => v.data.canManage)
  const canCollect = rows.every(v => v.data.canCollect && v.data.collection?.status !== 'running')
  const reports = [...new Map(rows.flatMap(r => r.data.inspections.history).map(h => [h.id, h])).values()]
    .sort((a, b) => b.createdAt - a.createdAt)
  const report = reports.find(v => v.id === selected) ?? reports[0]
  const ref = rows.length > 1 ? rows.find(r => r.id === referenceId) : undefined
  const reference = ref?.data.inspections.history.find(v => v.id === report?.id && v.sample)
  const entries = rows.flatMap(r => {
    const history = r.data.inspections.history
    const index = history.findIndex(h => h.id === report?.id), h = history[index]
    if (!h) return []
    const fields = differences(h, history.slice(index + 1), reference)
    const drift = fields.filter(k => k.drift).length
    const unknown = !h.sample || !h.baseline && !reference || fields.some(k => k.unknown)
    return [{ r, h, fields, drift, unknown, changes: fields.filter(k => k.changed).length }]
  })
  const visible = entries.filter(({r,h,drift,changes,unknown}) =>
    (result === 'all' || (result === 'drift' && drift) || (result === 'changes' && changes) ||
      (result === 'match' && !unknown && !drift) || (result === 'unknown' && unknown && !drift) ||
      (result === 'missing' && h.collection.status !== 'ready')) &&
    (r.name + ' ' + r.id).toLowerCase().includes(search.trim().toLowerCase()))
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
            <strong>{r.name}</strong> · {v.intervalHours || v.intervalMinutes ? '每 ' +
              (v.intervalMinutes ? v.intervalMinutes + ' 分钟' : v.intervalHours + ' 小时') + '盘点' +
              (r.data.nextAt ? ' · 下次自 ' + time(v.nextAt) + ' 起' : ' · 定时采集已暂停') : '手动盘点'}
            <div className={s.muted}>{v.baseline ? '基线快照 ' + time(v.baseline.collection.sampledAt) + ' · ' +
              (v.baseline.baselineFields?.map(k => fieldNames[k]).join('、') || '全部配置项') : '尚未设置基线'}</div>
            {m && <div><Tag>{m.endedAt || m.endsAt <= now ? '维护已结束' : m.startsAt <= now ? '维护中' : '计划维护'}</Tag>
              {time(m.startsAt)} 至 {time(m.endsAt)} · {m.reason} · 关联 {m.serviceCount ?? 0} 个服务地址
              {!!m.endedAt && <div className={s.muted}>已于 {time(m.endedAt)} 提前结束或取消</div>}</div>}
            {!!v.windows?.length && <details><summary>以往维护记录 · {v.windows.length}</summary>
              {v.windows.map(w => <div key={w.id} className={s.row}>
                {time(w.startsAt)} 至 {time(w.endsAt)} · {w.reason} · 关联 {w.serviceCount ?? 0} 个服务地址
                {w.endedAt ? ' · 已于 ' + time(w.endedAt) + ' 提前结束或取消' : ' · 到期结束'}
              </div>)}
            </details>}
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
          <Button disabled={!visible.length} onClick={() => exportReport(visible.map(({r,h,fields}) => ({
            server: r.name, nodeId: r.id, ...h, fields,
            reference: !h.baseline && reference ? ref?.name : undefined,
          })), report.id)}>导出当前可见报告</Button>
        </div>
        {rows.length > 1 && <div className={s.actions}>
          <Input className={s.grow} aria-label="筛选报告服务器" allowClear placeholder="服务器名称或编号" value={search} onChange={e => find(e.target.value)} />
          <Select aria-label="巡检结果" value={result} onChange={restrict} options={[
            { value: 'all', label: '全部结果' }, { value: 'drift', label: '偏离' },
            { value: 'match', label: '符合' }, { value: 'unknown', label: '未知' },
            { value: 'changes', label: '配置变更' }, { value: 'missing', label: '失败或缺失' },
          ]} />
          <span>当前 {visible.length} / {entries.length} 台</span>
          <span className={s.muted}>{reference ? '未设置基线的服务器参照本次报告中的 ' + ref?.name : '本次报告没有可用的参考机样本'}</span>
          {visible.length > 1 && visible.every(v => v.r.data.canManage) && visible.some(v => v.h.sample) &&
            <Button onClick={() => edit({ action: 'baseline', rows: visible.map(v => v.r), title: '批量设置配置基线', snapshotId: report.id })}>批量设置基线</Button>}
        </div>}
        {visible.map(({r,h,fields,drift,changes}) => {
          const shown = fields.filter(k => !changed || k.drift || k.changed || k.unknown)
          return <details key={r.id}>
            <summary>{r.name} · {status[h.collection.status] ?? '采集失败'} · {drift} 项偏离 · {changes} 项变更</summary>
            <div className={s.actions}>
              <span>采样 {time(h.collection.attemptedAt)} · {h.baselineId ? '基线 ' + h.baselineId.slice(0, 6) :
                reference ? '参考机 ' + ref?.name : '当时未设基线'}</span>
              {h.sample && r.data.canManage && <Button
                onClick={() => edit({ action: 'baseline', rows: [r], title: '设为配置基线', snapshotId: h.id })}>
                {r.data.inspections.baseline?.id === h.id ? '重设基线范围' : '设为基线'}</Button>}
            </div>
            {!h.sample ? <div className={s.problem}>本次未取得有效样本。</div> : shown.map(k => <div key={k.key} className={s.row}>
              <div className={s.grow}>
                <strong>{k.key}</strong> · {k.value}
                {k.drift && <Tag color="red">{h.baselineId ? '偏离基线' : '与参考机不同'}</Tag>}{k.changed && <Tag color="orange">较上次变更</Tag>}
                {k.unknown && <Tag>未知</Tag>}
                <div className={s.muted}>上次 {k.previous}{h.baselineId ? ' · 基线 ' + k.baseline : reference && ' · 参考机 ' + k.baseline}</div>
                {k.drift && h.baselineId && <small>保留记录中本轮偏离始于 {time(k.since)}</small>}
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
