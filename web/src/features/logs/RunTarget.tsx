import { useEffect, useState } from 'react'
import { Button, Select } from 'antd'
import type { LogSummary, TaskSummary } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { shortID } from '../../patterns/identifier'
import { PageLink } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { runStatus } from '../../patterns/runStatus'
import { useQuery } from '../../patterns/useQuery'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import s from '../../patterns/Fields.module.css'

type Props = Pick<Context, 'account' | 'client'> & { target: string }
type Cursor = { before: number; id: string }
const first = { before: 0, id: '' }
const denied = '当前账号无权查询执行图任务。请申请对应执行图的读取权限。'
const missing = '未找到可见运行，请核对完整编号或申请读取权限。'
export const validRunTarget = (id: string) => /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(id)

// Wait for a pause in manual entry. Never reuse a result for the previous ID.
function useRun(client: Context['client'], id: string) {
  const [settled, update] = useState(id)
  useEffect(() => {
    const timer = window.setTimeout(() => update(id), 250)
    return () => window.clearTimeout(timer)
  }, [id])
  const query = useQuery(client, 'graphTasks', { ...first, state: '', runId: id }, validRunTarget(id) && settled === id)
  return { ...query, run: query.data?.items.find(v => v.id === id) }
}

function RunInfo({ run }: { run: TaskSummary }) {
  return <div style={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
    <strong>{run.name}</strong>
    <div>{run.startedAt ? <time dateTime={new Date(run.startedAt).toISOString()}>启动于 {new Date(run.startedAt).toLocaleString('zh-CN')}</time> : '启动时间未知'} · {runStatus(run.status)}</div>
    <span onMouseDown={e => { e.preventDefault(); e.stopPropagation() }} onClick={e => e.stopPropagation()}>
      <CopyableID value={run.id} label="复制运行编号" />
    </span>
  </div>
}

export function RunSummary({ client, account, target }: Props) {
  const allowed = has(account, 'engine.read')
  const result = useRun(client, allowed ? target : '')
  if (!allowed || result.denied) return <div className={s.muted}>{denied}</div>
  if (result.error) return <NextStep kind="error" message={'运行摘要读取失败。' + result.error} retry={result.reload} />
  if (!validRunTarget(target)) return null
  if (result.data && !result.run) return <div className={s.muted}>{missing}</div>
  if (!result.run) return <div className={s.muted}>正在核对运行编号…</div>
  return <RunCard run={result.run} />
}

export function RunCard({ run }: { run: TaskSummary }) {
  return <div role="group" aria-label="目标运行" className={s.note}>
    <div className={s.actions}>
      <div className={s.grow}><RunInfo run={run} /></div>
      <PageLink to="engine" params={{ graph: run.object, run: run.id }} label="查看原运行" newTab />
    </div>
  </div>
}

// Load only the currently displayed page, without requesting a history feed.
// The query key includes source revisions as well as exact target IDs.
export function useSavedRuns({ client, account }: Pick<Context, 'client' | 'account'>, rows: LogSummary[]) {
  const allowed = has(account, 'engine.read')
  const tasks = rows.filter(v => v.kind === 'task' && validRunTarget(v.target))
  const runIds = [...new Set(tasks.map(v => v.target))]
  const scope = JSON.stringify(tasks.map(v => [v.id, v.revision]))
  const result = useQuery(client, 'graphTasks', { ...first, state: '', runIds }, allowed && runIds.length > 0, scope)
  const running = result.data?.items.some(v => runIds.includes(v.id) && v.state === 'running')
  useEffect(() => {
    if (!running) return
    const timer = window.setTimeout(result.reload, 5000)
    return () => window.clearTimeout(timer)
  }, [result.data, running])
  return { ...result, allowed }
}

export function SavedRun({ target, batch }: { target: string; batch: ReturnType<typeof useSavedRuns> }) {
  if (!batch.allowed || batch.denied) return <div className={s.muted}>{denied}</div>
  if (!validRunTarget(target)) return <div className={s.muted}>运行编号不可用，请核对来源。</div>
  if (batch.error) return <NextStep kind="error" message={'运行摘要读取失败。' + batch.error} retry={batch.reload} />
  if (!batch.data) return <div className={s.muted}>正在核对运行编号…</div>
  const run = batch.data.items.find(v => v.id === target)
  return run ? <RunCard run={run} /> : <div className={s.muted}>{missing}</div>
}

export function RunPicker({ client, account, target, pick, reviewing }: Props & { reviewing: boolean; pick: (value: string) => void }) {
  const allowed = has(account, 'engine.read')
  const [pages, move] = useState<Cursor[]>([])
  const [search, filter] = useState('')
  const tasks = useQuery(client, 'graphTasks', { state: '', ...(pages.at(-1) ?? first) }, allowed && !reviewing)
  const rows = tasks.data?.items
  const last = rows?.at(-1)
  const term = search.trim()
  const local = rows?.filter(v => [v.id, shortID(v.id), v.name, runStatus(v.status)].some(
    field => field.toLowerCase().includes(term.toLowerCase())))
  const exact = !!rows && validRunTarget(term) && !local?.some(v => v.id === term) && (!local?.length || term.length >= 20)
  const lookup = useRun(client, exact ? term : '')
  // The review reads its own summary. Discard the old options and refresh
  // the same cursor on return, even when access changed during review.
  if (reviewing) return null
  const options = lookup.run ? [lookup.run] : local
  if (!allowed || tasks.denied || lookup.denied) return <div className={s.muted}>{denied} 可手填运行编号，保存时会检查目标及权限。</div>
  if (tasks.error) return <NextStep kind="error" message={'运行列表读取失败。' + tasks.error} retry={tasks.reload} />
  if (!pages.length && rows?.length === 0) return <div className={s.muted}>暂无可见运行。请先运行执行图，或核对可读范围。 <PageLink to="engine" label="前往执行图" newTab /></div>
  const loading = !rows || exact && !lookup.data && !lookup.error
  return <div className={s.field}>
    可选目标
    <Select aria-label="可选目标" placeholder="选择运行或粘贴完整编号" virtual={false}
      loading={loading} notFoundContent={loading ? '正在查询…' : lookup.error ?
        <div onMouseDown={e => e.preventDefault()}><NextStep kind="error" message={'运行查询失败。' + lookup.error} retry={lookup.reload} /></div> : missing}
      value={target || undefined} labelRender={() => shortID(target)}
      showSearch={{ filterOption: false, onSearch: filter, searchValue: search }}
      options={options?.map(run => ({ value: run.id, label: run.name + ' · ' + shortID(run.id), run }))}
      optionRender={({ data }) => <RunInfo run={data.run} />}
      onOpenChange={open => { if (!open) filter('') }} onChange={pick} />
    <div className={s.muted}>按名称筛选本页，输入完整运行编号可跨页查找。</div>
    {(!!pages.length || tasks.data?.more) && <div className={s.actions}>
      <Button disabled={!pages.length} onClick={() => move(pages.slice(0, -1))}>较新运行</Button>
      <Button disabled={!tasks.data?.more || !last}
        onClick={() => last && move([...pages, { before: last.updatedAt, id: last.id }])}>更早运行</Button>
    </div>}
  </div>
}
