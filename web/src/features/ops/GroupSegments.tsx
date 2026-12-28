import { Alert, Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { OpsDefinition, OpsDetail, OpsExpansion, OpsGroupSegment, OpsSummary } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { shortID } from '../../patterns/identifier'
import s from '../../patterns/Fields.module.css'
import css from './GroupSegments.module.css'

export function segmentTargets(value: OpsExpansion, part?: OpsGroupSegment | null) {
  if (!part) return value.tooMany ? [] : value.targets
  const offset = value.segments?.slice(0, part.index - 1).reduce((n, v) => n + v.size, 0) ?? 0
  return value.targets.slice(offset, offset + part.size)
}

export function matchesSelection(d: OpsDefinition, value: OpsExpansion) {
  const p = d.segment
  if (p) {
    const live = value.segments?.find(v => v.index === p.index)
    if (!live || live.stamp !== p.stamp || live.groupId !== p.groupId || live.roundId !== p.roundId ||
      live.size !== p.size || live.count !== p.count || live.eligible !== p.eligible ||
      value.submitted?.some(v => v.index === p.index)) return false
  } else if (value.tooMany) return false
  const targets = segmentTargets(value, p)
  return d.nodes.length === targets.length && targets.every(v => d.nodes.includes(v.node))
}

export function SegmentLabel({ part }: { part?: OpsGroupSegment | null }) {
  return part && <div>第 {part.index} / {part.count} 段 · 本段 {part.size} 台 · 另有 {part.eligible - part.size} 台不在本段</div>
}

function Receipt({ run }: { run: OpsSummary }) {
  const label: Record<string, string> = {
    success: '已成功', running: '执行中', paused: '已暂停', review: '待核对', failed: '已失败', blocked: '已阻断',
  }
  return <span>
    <Tag color={run.stopped || run.unconfirmed || run.failed ? 'orange' : run.status === 'success' ? 'green' : 'blue'}>
      {run.stopped ? '已结束' : label[run.status] || '已提交'}</Tag>
    {!!run.pending && '未开始 ' + run.pending + ' '}
    {!!run.stopped && '未派发 ' + run.stopped + ' '}
    {!!run.failed && '失败 ' + run.failed + ' '}
    {!!run.unconfirmed && '待核对 ' + run.unconfirmed}
  </span>
}

export function SegmentList({ value, selected, select, current, scheduled }: {
  value: OpsExpansion; selected?: number; select?: (n: number) => void; current?: OpsSummary; scheduled?: boolean
}) {
  const receipts = new Map(value.submitted?.map(v => [v.index, v.run]))
  const parts = value.segments ?? []
  const pending = parts.reduce((n, v) => n + (receipts.has(v.index) ? 0 : v.size), 0)
  return <div className={s.stack}>
    {scheduled ? <span>共 {parts.length} 段。定时计划仅覆盖所选的一段，其他段需另建方案。</span> :
      <div><strong>已提交 {receipts.size} / {parts.length} 段 · 未提交 {pending} 台</strong>
        <span className={s.muted}>　每段单独预检和提交，其他段不会自动执行。</span></div>}
    <div className={css.parts}>
      {parts.map(v => {
        const run = receipts.get(v.index)
        const active = run && run.id === current?.id
        const title = '第 ' + v.index + ' 段 · ' + v.size + ' 台'
        if (!run && select) return <Button key={v.index} aria-pressed={selected === v.index}
          type={selected === v.index ? 'primary' : 'default'} onClick={() => select(v.index)}>{title}</Button>
        return <div className={css.receipt} key={v.index}>
          <strong>{title}</strong>
          {run ? <>
            <Receipt run={active && current && current.revision >= run.revision ? current : run} />
            {active ? <span>当前任务</span> : <PageLink to="ops" params={{ run: run.id }} label={'查看第 ' + v.index + ' 段'} newTab={!!select} />}
          </> : <span className={s.muted}>未提交</span>}
        </div>
      })}
    </div>
  </div>
}

export function GroupRound({ client, detail, start, busy }: {
  client: Client; detail: OpsDetail; start: (d: OpsDefinition) => void; busy: boolean
}) {
  const { definition: d, summary } = detail
  const part = d.segment
  const roundId = part?.roundId || summary.id
  const progress = useQuery(client, 'opsExpand', {
    roundId, snapshotId: d.snapshotId || '', kind: d.kind, scheduled: false,
  }, !!part && !summary.due && !d.cron)
  if (!part || summary.due || d.cron) return null
  const value = progress.data
  const next = value?.segments?.find(v => !value.submitted?.some(x => x.index === v.index))
  function begin(segment: OpsGroupSegment) {
    start({ ...d, id: '', revision: 0, nodes: [], batches: [], segment })
  }
  return <section aria-label="分组进度" className={s.note}>
    <div className={s.stack}>
      <div className={s.actions}>
        <strong className={s.grow}>分组进度{value && ' · ' + value.group} · 第 {part.index} 段</strong>
        <span title={roundId}>本轮 {shortID(roundId)}</span>
        <Button size="small" disabled={busy} onClick={progress.reload}>刷新整组</Button>
      </div>
      {progress.error && <Alert type="warning" title="无法核对本轮分组，原任务回执仍可查看。"
        description={<>{progress.error}　<PageLink to="servers" params={{ view: 'groups' }} label="检查分组" /></>} />}
      {value && <>
        <div>可用 {value.targets.length} 台 · 已排除 {value.excluded.length} 项</div>
        <SegmentList value={value} current={summary} />
        <div className={s.actions}>
          {next && <Button type="primary" disabled={busy} onClick={() => begin(next)}>选择未提交段</Button>}
          <Button disabled={busy} onClick={() => begin({ ...part, roundId: undefined })}>按此快照另开一轮</Button>
          <span className={s.muted}>另开一轮可以重新选择已提交的段。重试失败项请打开原任务。</span>
        </div>
      </>}
    </div>
  </section>
}
