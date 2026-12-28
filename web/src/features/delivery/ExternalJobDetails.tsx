import { useState } from 'react'
import { Alert, Button, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ExternalJob, ExternalJobChange, ExternalJobCycle, ExternalJobReceipt, ExternalJobRef } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import CopyValue from '../../patterns/CopyValue'
import s from '../../patterns/Fields.module.css'

export type ExternalReview = {
  change: ExternalJobChange
  job?: ExternalJob
  receipt?: ExternalJobReceipt
  cycle?: ExternalJobCycle
  next?: number
}

const labels: Record<string, string> = {
  success: '按时成功', failed: '执行失败', paused: '已暂停', waiting: '等待回执', missed: '逾期未报', recovered: '已恢复',
}

export function ExternalStatus({ state }: { state: string }) {
  const color = state === 'failed' || state === 'missed' ? 'red' :
    state === 'success' || state === 'recovered' ? 'green' : state === 'waiting' ? 'blue' : 'default'
  return <Tag color={color}>{labels[state] ?? state}</Tag>
}

export function stamp(at: number, timeZone: string) {
  if (!at) return '—'
  const date = new Date(at)
  try { return date.toLocaleString('zh-CN', { timeZone, hour12: false }) }
  catch { return date.toISOString() }
}

export function jobRef(v: ExternalJob): ExternalJobRef {
  return { projectId: v.projectId, service: v.service, serviceRevision: v.serviceRevision, id: v.id, revision: v.revision }
}

// The example reads the header from standard input. The actual bearer value
// is never interpolated into a copied command line, a URL or a log.
export function ExternalExamples({ job }: { job: ExternalJob }) {
  const path = window.location.origin + '/hooks/external-jobs/' + job.id + '/report'
  const example = (result: string) =>
    "printf 'X-Matrestra-Job-Token: %s\\n' \"$MATRESTRA_JOB_TOKEN\" | curl --fail-with-body -X POST '" + path +
    "' -H @- -H 'Content-Type: application/json' --data \"{\\\"result\\\":\\\"" + result +
    "\\\",\\\"runId\\\":\\\"$RUN_ID\\\",\\\"plannedAt\\\":$PLANNED_AT_MS}\""
  return <details>
    <summary>回执地址与调用示例</summary>
    <div className={s.stack}>
      <div className={s.code}>{path}</div>
      <div>将凭据保存在脚本的 MATRESTRA_JOB_TOKEN 环境变量中。RUN_ID 可用 UUID，重试上报时保持不变，补跑请使用新的标识。</div>
      <div>PLANNED_AT_MS 为本次计划完成时间的 Unix 毫秒值。可选摘要 summary 最多 500 个字符，请勿包含机密信息。</div>
      {job.nextDue > 0 && <div className={s.actions}>下次计划时间戳 <code>{job.nextDue}</code>
        <CopyValue label="复制计划时间戳" value={String(job.nextDue)} /></div>}
      {['SUCCESS', 'FAILED'].map(result => <div key={result}>
        <pre className={s.wrap}>{example(result)}</pre>
        <CopyValue label={result === 'SUCCESS' ? '复制成功示例' : '复制失败示例'} value={example(result)} />
      </div>)}
    </div>
  </details>
}

type HistoryProps = { job: ExternalJob; canManage: boolean; review: (v: ExternalReview) => void }

function Receipt({ job, canManage, review, receipt: r, cycles }: HistoryProps & { receipt: ExternalJobReceipt; cycles: ExternalJobCycle[] }) {
  const [due, select] = useState<number>()
  const options = cycles.filter(c => c.state !== 'paused' && (!r.plannedAt || c.due === r.plannedAt))
  const cycle = options.find(c => c.due === due)
  return <div className={s.row}>
    <div className={s.grow}>
      <div className={s.actions}>
        <Tag color={r.result === 'success' ? 'green' : 'red'}>{r.result === 'success' ? '成功' : '失败'}</Tag>
        <strong>{r.runId || '未提供运行标识'}</strong>
        <CopyableID value={r.id} label="复制回执编号" />
      </div>
      <div className={s.muted}>收到 {stamp(r.receivedAt, job.timeZone)} · 指定计划 {stamp(r.plannedAt, job.timeZone)}</div>
      <div>{r.due ? '归属周期 ' + stamp(r.due, job.timeZone) : '尚未归入周期'}</div>
      {r.summary && <div className={s.wrap}>{r.summary}</div>}
      {!r.due && canManage && job.enabled && (options.length ? <div className={s.actions}>
        <Select aria-label="归入周期" placeholder="选择目标周期" value={cycle?.due} onChange={select}
          options={options.map(v => ({ value: v.due, label: stamp(v.due, job.timeZone) + ' · ' + labels[v.state] }))} />
        <Button disabled={!cycle} onClick={() => cycle && review({ job, receipt: r, cycle, change: {
          ...jobRef(job), action: 'assign', receiptId: r.id, plannedAt: cycle.due,
        } })}>核对归属</Button>
      </div> : <span className={s.muted}>最近的周期中没有与本次回执匹配的有效计划。</span>)}
    </div>
  </div>
}

export function ExternalHistory({ client, ...props }: HistoryProps & { client: Client }) {
  const { job } = props
  const { data, error, reload } = useQuery(client, 'externalJobHistory', jobRef(job))
  return <div className={s.stack}>
    <div className={s.actions}><strong className={s.grow}>最近周期</strong><Button onClick={reload}>刷新历史</Button></div>
    {error && <Alert type="error" title={error} />}
    {data && <>
      <div>
        {!data.cycles.length && <span className={s.muted}>尚无周期</span>}
        {data.cycles.map(c => <div key={c.due} className={s.row}>
          <ExternalStatus state={c.state} />
          <div className={s.grow}>
            <div>计划 {stamp(c.due, job.timeZone)} · 截止 {stamp(c.deadline, job.timeZone)}</div>
            {!!c.abnormalAt && <div>首次异常 {stamp(c.abnormalAt, job.timeZone)}</div>}
            {!!c.recoveredAt && <div>恢复 {stamp(c.recoveredAt, job.timeZone)}</div>}
          </div>
          <CopyValue label="复制周期时间戳" value={String(c.due)} />
        </div>)}
      </div>
      <strong>最近回执</strong>
      <div>
        {!data.receipts.length && <span className={s.muted}>尚无回执</span>}
        {data.receipts.map(v => <Receipt key={v.id} {...props} receipt={v} cycles={data.cycles} />)}
      </div>
      <span className={s.muted}>周期和回执各显示最近 50 条。时间按 {job.timeZone} 显示。</span>
    </>}
  </div>
}
