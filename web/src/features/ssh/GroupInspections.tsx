import { useState } from 'react'
import { Alert, Button, Checkbox, InputNumber, Modal, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { NodeGroup, SSHGroupInspection, SSHGroupInspectionRequest, SSHGroupReport, SSHInspectionSnapshot, SSHMetrics, SSHServerSample } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { Panel } from '../../ui'
import { differences, facts, fieldNames } from './Inspections'
import { bytes } from './ServerInfo'
import s from '../../patterns/Fields.module.css'

type Row = { id: string; name: string; data: SSHMetrics }
type Props = { client: Client; group: NodeGroup; rows: Row[]; refresh: () => void }
const time = (ms?: number) => ms ? new Date(ms).toLocaleString() : '未采样'

function measured(sample: SSHServerSample, field: string) {
  if (field === 'disks') return sample.disks.map(v => v.mount + ' ' + bytes(v.totalBytes)).join('、')
  const raw = facts(sample)[fieldNames[field]!]
  return raw && ['memoryBytes', 'swapBytes'].includes(field) ? bytes(Number(raw)) : raw
}

function GroupEditor({ client, state, report, rows, close, done }: {
  client: Client; state: SSHGroupInspection; report?: SSHGroupReport; rows: Row[]; close: () => void; done: () => void
}) {
  const { busy, run, error } = useAction()
  const samples = report?.items.filter(item => item.sample) ?? []
  const initial = state.baselines[0]
  const [reference, select] = useState(() => samples.find(v => v.serverId === initial?.referenceId) ?? samples[0])
  const [fields, choose] = useState(() => initial?.fields ?? Object.keys(fieldNames))
  const [minutes, change] = useState(state.intervalMinutes)
  const available = Object.keys(fieldNames).filter(k => reference?.sample && measured(reference.sample, k))
  const selected = fields.filter(k => available.includes(k))
  const invalidSchedule = minutes > 0 && rows.some(v => !v.data.settings.enabled || !v.data.nextAt || v.data.settings.intervalSeconds > minutes * 60)
  return <Modal open title={report ? '确认分组基线 v' + (state.version + 1) : '分组定时盘点'}
    cancelText="取消" okText={report ? '确认基线' : '保存盘点周期'} onCancel={close} confirmLoading={busy}
    okButtonProps={{ disabled: report ? !selected.length : invalidSchedule }}
    onOk={() => void run(async () => {
      await client.call('sshGroupInspection', {
        action: report ? 'baseline' : 'schedule', groupId: state.groupId, groupRevision: state.groupRevision,
        expectedVersion: state.version, expectedIntervalMinutes: state.intervalMinutes,
        ...(report ? { reportId: report.id, referenceId: reference?.serverId, fields: selected } : { intervalMinutes: minutes }),
      })
      done()
    })}>
    <div className={s.stack}>
      {error && <Alert type="error" title={error} />}
      {report ? <>
        <span>使用 {time(report.createdAt)} 的实测配置。历史报告保留当时的基线版本，单机基线保持不变。</span>
        <label className={s.field}>取值服务器
          <Select aria-label="分组基线取值服务器" value={reference?.serverId}
            onChange={id => select(samples.find(v => v.serverId === id))}
            options={samples.map(item => ({ value: item.serverId, label: rows.find(r => r.id === item.serverId)?.name }))} />
        </label>
        {Object.entries(fieldNames).map(([key, label]) => <Checkbox key={key} disabled={!available.includes(key)}
          checked={selected.includes(key)} onChange={e => choose(e.target.checked ? [...fields, key] : fields.filter(k => k !== key))}>
          {label} · {reference?.sample && measured(reference.sample, key) || '本次未取得'}
        </Checkbox>)}
        <span className={s.muted}>仅可勾选本次实测到的配置项。Docker 和 Compose 显示已安装的软件包版本。</span>
      </> : <>
        <label className={s.field}>盘点间隔（分钟）
          <InputNumber aria-label="分组盘点间隔（分钟）" value={minutes} min={0} max={10080} precision={0} onChange={v => change(v ?? 0)} />
        </label>
        <span>设为 0 停用。到期时汇总各主机在本周期内的新采样，没有新样本时标为未知。</span>
        {invalidSchedule && <Alert type="warning" title="请先为全组开启定时采集，盘点间隔不能短于任一服务器的采样周期。" />}
      </>}
    </div>
  </Modal>
}

function groupRow(report: SSHGroupReport, state: SSHGroupInspection, id: string): SSHInspectionSnapshot | undefined {
  const item = report.items.find(v => v.serverId === id)
  if (!item) return
  const baseline = state.baselines.find(v => v.version === report.version)
  return { id: report.id, scheduled: report.scheduled, createdAt: report.createdAt,
    collection: item.collection, sample: item.sample, baselineId: baseline?.reportId, baseline: baseline?.sample, baselineFields: baseline?.fields }
}

export default function GroupInspections({ client, rows, group, refresh }: Props) {
  const { busy, error, run } = useAction()
  const [editing, edit] = useState<{ state: SSHGroupInspection; report?: SSHGroupReport }>()
  const [selected, show] = useState('')
  const [progress, update] = useState(0)
  const [changed, filter] = useState(false)
  const name = (id: string) => rows.find(v => v.id === id)?.name ?? id
  const query = { groupId: group.id, groupRevision: group.revision }
  const view = useQuery(client, 'sshGroupInspection', { ...query, action: 'view' }, true,
    JSON.stringify(rows.map(v => [v.data.settings.target, v.data.collection?.attemptedAt])))
  const state = view.data
  const current = state?.baselines[0]
  const report = state?.reports.find(v => v.id === selected) ?? state?.reports[0]
  const canCollect = rows.every(v => v.data.canCollect && v.data.collection?.status !== 'running')
  const create = () => void run(async () => {
    if (!state) return
    const targets: NonNullable<SSHGroupInspectionRequest['targets']> = []
    update(0)
    try {
      const limit = Math.max(1, Math.min(...rows.map(r => r.data.monitor?.concurrency ?? 3)))
      for (let i = 0; i < rows.length; i += limit) {
        const batch = await Promise.all(rows.slice(i, i + limit).map(async r => {
          const target = r.data.settings.target
          const { attemptedAt } = await client.call('sshCollect', target)
          return { target, revision: r.data.inspections.revision, attemptedAt }
        }))
        targets.push(...batch)
        update(targets.length)
      }
      const saved = await client.call('sshGroupInspection', { ...query, action: 'record', expectedVersion: state.version, targets })
      show(saved.reports[0]?.id ?? '')
      view.reload()
    } finally { refresh() }
  })
  return <Panel title={'分组基线 · ' + group.name} extra={<Button size="small" onClick={view.reload}>刷新分组报告</Button>}>
    <div className={s.stack}>
      {(view.error || error) && <Alert type="error" title={view.error || error} />}
      {state && <>
        {state.stale && <Alert type="warning" title="分组或 SSH 接入已变化，请重新盘点并确认基线。原配置和报告已隔离。" />}
        <div className={s.actions}>
          {current ? <strong>已确认基线 v{current.version} · {name(current.referenceId)}</strong> : <span>暂无适用基线</span>}
          <span>{state.intervalMinutes ? '每 ' + state.intervalMinutes + ' 分钟 · ' +
            (rows.some(r => r.data.monitor?.enabled === false) ? '空间定时盘点已暂停' : state.nextAt ? '下次 ' + time(state.nextAt) : '已暂停') : '未定时'}</span>
          {state.canManage ? <>
            <Button disabled={!canCollect} loading={busy} type="primary" onClick={create}>
              {busy ? '盘点中 ' + progress + '/' + rows.length : '整组盘点'}
            </Button>
            {current && <Button onClick={() => edit({ state })}>分组定时盘点</Button>}
          </> : <Tag>只读</Tag>}
        </div>
        {!!state.baselines.length && <details><summary>基线版本记录</summary>
          {state.baselines.map(b => <div key={b.version}>
            <strong>v{b.version} · {name(b.referenceId)} · {time(b.confirmedAt)}</strong>
            {b.fields.map(key => <div className={s.muted} key={key}>{fieldNames[key]} · {measured(b.sample, key)}</div>)}
          </div>)}
        </details>}
        {report ? <>
          <div className={s.actions}>
            <Select aria-label="分组盘点报告" className={s.grow} value={report.id} onChange={show}
              options={state.reports.map(v => ({ value: v.id, label: time(v.createdAt) + (v.scheduled ? ' · 定时' : ' · 手动') +
                (state.baselines.some(b => b.version === v.version) ? ' · 基线 v' + v.version : ' · 当时未设基线') }))} />
            <Checkbox checked={changed} onChange={e => filter(e.target.checked)}>仅偏离和未知项</Checkbox>
            {state.canManage && state.version === report.version && report.items.some(v => v.sample) &&
              <Button onClick={() => edit({ state, report })}>{current ? '更新分组基线' : '建立分组基线'}</Button>}
          </div>
          {report.items.map(item => {
            const history = state.reports.slice(state.reports.indexOf(report)).map(r => groupRow(r, state, item.serverId))
              .filter((v): v is SSHInspectionSnapshot => !!v)
            const fields = differences(history[0]!, history.slice(1))
            return <details key={item.serverId}>
              <summary>{name(item.serverId)} · {item.sample ? fields.filter(v => v.drift).length + ' 项偏离' : '无有效样本'} · {time(item.collection.attemptedAt)}</summary>
              {fields.filter(v => !changed || v.drift || v.unknown).map(v => <div key={v.key} className={s.row}>
                <div className={s.grow}>{v.key} · {v.value}
                  <div className={s.muted}>上次 {v.previous} · 基线 {v.baseline}</div>
                </div>
                {v.drift && <Tag color="red">偏离</Tag>}
                {v.unknown && <Tag>未知</Tag>}
              </div>)}
            </details>
          })}
        </> : <span className={s.muted}>整组盘点会保留最近 12 份分组报告，供确认配置基线和查看偏离。</span>}
      </>}
      {editing && editing.state === state && state.canManage && <GroupEditor {...editing} client={client} rows={rows} close={() => edit(undefined)}
        done={() => { edit(undefined); view.reload() }} />}
    </div>
  </Panel>
}
