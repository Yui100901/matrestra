import { useLayoutEffect, useRef, useState } from 'react'
import { Alert, Button, Checkbox, Input, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { NodeGroup, SSHGroupInspection } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { bytes } from './ServerInfo'
import { displayFact } from './inspectionFacts'
import { fieldOutcomes, filteredReport, filterNames, groupReport, outcomes, type ComparisonFilter } from './groupComparison'
import s from '../../patterns/Fields.module.css'

const at = (n: number | null) => n ? new Date(n).toLocaleString() : '无记录'
const observations: Record<string, string> = {
  ready: '采样完成', partial: '部分缺失', timeout: '超时', unreachable: '连接失败', authentication_failed: '认证失败',
  unsupported: '不支持当前系统', maintenance: '维护中', interrupted: '采集中断', unavailable: '本次无新样本',
}
type Props = {
  client: Client; group: NodeGroup; rows: { id: string; name: string }[]; state: SSHGroupInspection; reportId: string
  refresh: () => void
}

export default function GroupInspectionReport({ client, group, rows, state, reportId, refresh }: Props) {
  const [status, restrict] = useState<ComparisonFilter>('ALL')
  const [search, find] = useState('')
  const [changesOnly, change] = useState(false)
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  const pending = useRef<AbortController | null>(null)
  useLayoutEffect(() => {
    function cancel() {
      if (document.hidden && pending.current) {
        pending.current.abort()
        fail('页面已切到后台，请刷新报告后重新导出。')
      }
    }
    document.addEventListener('visibilitychange', cancel)
    return () => {
      document.removeEventListener('visibilitychange', cancel)
      pending.current?.abort()
    }
  }, [client, group.id, group.revision, reportId])
  const report = groupReport(group, rows, state, reportId)
  const retry = <Button onClick={refresh}>刷新报告</Button>
  if (!report || error) return <Alert type="warning" title={error || '无法核对本次报告的分组和全部成员。'} action={retry} />
  const selection = { status, search, changesOnly }
  const visible = filteredReport(report, selection)
  const filtered = status !== 'ALL' || !!search.trim() || changesOnly
  const { MATCH, DRIFT, UNKNOWN } = report.counts

  async function download(selected: boolean) {
    if (pending.current || !report || document.hidden) return
    const job = new AbortController()
    pending.current = job
    wait(true)
    try {
      const latest = await client.call('sshGroupInspection', {
        action: 'export', groupId: group.id, groupRevision: group.revision, reportId,
        expectedVersion: report.groupVersionAtSampling,
      }, undefined, job.signal)
      if (job.signal.aborted || client.signal.aborted || document.hidden) return
      const fresh = groupReport(group, rows, latest, reportId)
      if (!fresh || JSON.stringify(report) !== JSON.stringify(fresh)) {
        fail('报告内容或比较依据已变化，请刷新并核对后再导出。')
        return
      }
      const output = selected ? filteredReport(fresh, selection) : fresh
      const body = JSON.stringify({ ...output, scope: selected ? 'FILTERED' : 'FULL' }, null, 2)
      const url = URL.createObjectURL(new Blob([body + '\n'], { type: 'application/json;charset=utf-8' }))
      const link = document.createElement('a')
      link.href = url
      link.download = 'group-inspection-' + fresh.id + (selected ? '-filtered' : '') + '.json'
      link.click()
      window.setTimeout(() => URL.revokeObjectURL(url), 60000)
    } catch {
      if (!job.signal.aborted && !client.signal.aborted) fail('无法复核报告、分组或全部服务器的访问权限，未导出文件。')
    } finally {
      if (pending.current === job) {
        pending.current = null
        if (!job.signal.aborted && !client.signal.aborted) wait(false)
      }
    }
  }

  return <section className={s.stack} aria-label="分组盘点对比">
    <div className={s.actions}>
      <strong className={s.grow}>符合 {MATCH} · 偏离 {DRIFT} · 未知 {UNKNOWN}</strong>
      {filtered && <Button disabled={busy || !visible.hosts.length} onClick={() => void download(true)}>导出筛选 JSON</Button>}
      <Button disabled={busy} onClick={() => void download(false)}>导出整份 JSON</Button>
    </div>
    {!report.baseline && <span className={s.muted}>本次没有可用的已确认基线，符合性列为未知，仍可对比上次成功值。</span>}
    {state.version > report.groupVersionAtSampling && <span className={s.muted}>采样后基线已更新。请重新盘点后再确认新基线。</span>}
    <div className={s.actions}>
      <Select aria-label="筛选对比结果" disabled={busy} value={status} onChange={restrict}
        options={(Object.keys(filterNames) as ComparisonFilter[]).map(key => ({
          value: key, label: filterNames[key] + '（' + filteredReport(report, { status: key, search: '', changesOnly: false }).hosts.length + '）',
        }))} />
      <Input aria-label="筛选分组服务器" disabled={busy} allowClear className={s.grow} placeholder="服务器名称或编号"
        value={search} onChange={e => find(e.target.value)} />
      <Checkbox disabled={busy} checked={changesOnly} onChange={e => change(e.target.checked)}>仅显示差异、变更和未知项</Checkbox>
      <span>当前 {visible.hosts.length} / {report.hosts.length} 台</span>
    </div>
    {busy && <span role="status">正在核对报告和当前访问权限</span>}
    {!visible.hosts.length && <span>当前筛选条件下没有服务器。</span>}
    {visible.hosts.map(v => <details key={v.serverId}>
      <summary>
        <strong>{v.name}</strong> · <Tag color={v.status === 'DRIFT' ? 'red' : v.status === 'MATCH' ? 'green' : undefined}>{outcomes[v.status]}</Tag>
        {v.differences} 项偏离 · {v.changes} 项变更 · {observations[v.sampleStatus] ?? '未取得样本'}
      </summary>
      <div className={s.actions}>
        <code className={s.code}>{v.serverId}</code>
        <span>本次采样 {at(v.sampledAt)}</span>
        <span>最近成功 {at(v.lastSuccessfulAt)}</span>
        <PageLink to="servers" params={{ server: v.serverId, tab: 'metrics' }} label="服务器详情" />
      </div>
      {!v.fields.length && <div className={s.muted}>没有差异、变更或未知项。</div>}
      {v.fields.map(f => <div key={f.label} className={s.row}>
        <div className={s.grow}>
          <strong>{f.label}</strong> · {displayFact(f.label, f.actual, bytes)}
          <div className={s.muted}>上次成功 {displayFact(f.label, f.previous, bytes)} · 基线 {f.status === 'EXCLUDED' ? '未纳入' : displayFact(f.label, f.expected, bytes)}</div>
          {f.firstDifferentAt && <small>保留记录中本轮偏离始于 {at(f.firstDifferentAt)}</small>}
        </div>
        {f.changed && <Tag color="orange">较上次变更</Tag>}
        <Tag color={f.status === 'DIFFERENT' ? 'red' : undefined}>{fieldOutcomes[f.status]}</Tag>
      </div>)}
    </details>)}
  </section>
}
