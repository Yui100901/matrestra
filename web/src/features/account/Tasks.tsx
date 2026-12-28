import CopyableID from '../../patterns/CopyableID'
import { useState } from 'react'
import { Alert, Button, Select, Tag } from 'antd'
import { endpoints } from '../../api/routes'
import type { TaskQuery, TaskSummary } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import Segments from '../../patterns/Segments'
import NextStep from '../../patterns/NextStep'
import { batchLabel, pendingChecks } from '../../patterns/deviceFields'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from './Workspace'
import ReviewTasks from './ReviewTasks'
import { available, canExecute, canReview, sources } from './taskSources'
import { useReviews } from './useReviews'
import s from '../../patterns/Fields.module.css'

type Source = (typeof sources)[number]
const states: Record<string, string> = { running: '进行中', pending: '待处理', failed: '失败', finished: '完成' }
const colors: Record<string, string> = { running: 'processing', pending: 'warning', failed: 'error', finished: 'default' }
const status: Record<string, string> = {
  executed: '已核对 · 已执行', not_executed: '已核对 · 未执行', reconciled: '已人工核对',
  review: '待核对', paused: '已暂停', draining: '本批结束后暂停', stopping: '正在停止', stopped: '已停止',
  disabled: '已停用', unknown: '回执待核对', partial: '部分执行成功', revoked: '授权失效', running: '执行中',
  timeout: '超时', waiting: '等待中', success: '成功', cancelled: '已取消', failed: '执行失败', skipped: '已跳过',
}
function destination(source: Source, task: TaskSummary): Record<string, string> {
  if (source.id === 'actions') return { node: task.object, operation: task.id }
  if (source.id === 'engine') return { graph: task.object, run: task.id }
  if (source.id === 'delivery') return { project: task.object, panel: 'builds', build: task.id }
  if (source.id === 'ops') return { run: task.id }
  return { batch: task.id }
}
function useSource({ client, account }: Context, source: Source, input: TaskQuery, selected: string) {
  const allowed = available(account, source)
  const info = !endpoints[source.query] ? '未安装' : !allowed ? '缺少查看权限' : ''
  const enabled = !info && (!selected || source.id === selected)
  const result = useQuery(client, source.query, input, enabled)
  const loading = enabled && !result.data && !result.error
  return { source, info, enabled, loading, ...result }
}

function TaskSwitcher({ context, reviewing }: { context: Context; reviewing: boolean }) {
  const { replaceQuery } = useNavigation()
  return <div className={s.actions} role="group" aria-label="任务视图">
    <Button type={reviewing ? 'default' : 'primary'} aria-pressed={!reviewing}
      onClick={() => replaceQuery(q => q.delete('view'))}>执行任务</Button>
    <Button type={reviewing ? 'primary' : 'default'} aria-pressed={reviewing}
      onClick={() => replaceQuery(q => q.set('view', 'reviews'))}>待我审批{!reviewing && <ReviewCount {...context} />}</Button>
  </div>
}

function ReviewCount(props: Context) {
  const { total, loading, problems, enabled } = useReviews(props)
  if (loading) return null
  if (problems.length === enabled.length) return <span> · 读取失败</span>
  return <span> · {total}{problems.length > 0 && '（部分来源）'}</span>
}

export default function Tasks(props: Context) {
  const { params } = useNavigation()
  const approvals = canReview(props.account)
  const execution = canExecute(props.account)
  const reviewing = approvals && (!execution || params.get('view') === 'reviews')
  return <div className={s.stack}>
    {approvals && execution && <TaskSwitcher context={props} reviewing={reviewing} />}
    {reviewing ? <ReviewTasks {...props} /> : <ExecutionTasks {...props} />}
  </div>
}

function ExecutionTasks(props: Context) {
  const { memory, params } = useNavigation()
  const follow = params.get('source') === 'actions' && params.get('state') === 'pending'
  const showOps = available(props.account, sources[4])
  const ops = showOps && params.get('source') === 'ops'
  const requested = params.get('state') ?? ''
  const [state, filter] = useState(memory.filters?.filter ?? (follow ? 'pending' : ops && Object.hasOwn(states, requested) ? requested : ''))
  const [selected, pick] = useState(memory.filters?.kind ?? (follow ? 'actions' : ops ? 'ops' : ''))
  const [cursors, move] = useState(memory.filters?.cursors ?? [])
  const q = { state, ...(cursors.at(-1) ?? { before: 0, id: '' }) }
  const requests = [
    useSource(props, sources[0], q, selected),
    useSource(props, sources[1], q, selected),
    useSource(props, sources[2], q, selected),
    useSource(props, sources[3], q, selected),
    useSource(props, sources[4], q, selected),
  ]
  const members = useRead(props.client, 'members', props.account.permissions.includes('iam.members'))
  const names = new Map(members.data?.map(v => [v.id, v.displayName]))
  names.set(props.account.member.id, props.account.member.displayName)
  const enabled = requests.filter(v => v.enabled)
  const loading = enabled.some(v => v.loading)
  const rows = enabled.flatMap(v => v.data?.items.map(task => ({ source: v.source, task })) ?? [])
    .sort((a, b) => b.task.updatedAt - a.task.updatedAt || b.task.id.localeCompare(a.task.id))
  const active = enabled.find(v => v.source.id === selected)
  const last = active?.data?.items.at(-1)
  const problems = enabled.filter(v => v.error)
  useListPosition(memory, !loading, { keyword: '', kind: selected, filter: state, cursors })
  function choose(id: string) { pick(id); move([]) }
  function reset() { filter(''); choose('') }
  const filtered = !!(state || selected || cursors.length)
  const permissions = <PageLink to="capabilities" label="查看我的权限" />
  return <div className={s.stack}>
    <PageHeader title="任务中心" description="按最近更新时间查看进度。选择一条记录回到原模块，核对详情或处理。"
      actions={<Button disabled={!enabled.length || loading} onClick={() => enabled.forEach(v => v.reload())}>刷新任务</Button>} />
    <Panel title="筛选任务">
      <div className={s.stack}>
        <div className={s.fields}>
          <div className={s.field}>任务状态
            <Segments label="任务状态" value={state} options={{ '': '全部', ...states }} change={v => { filter(v); move([]) }} />
          </div>
          <label className={s.field}>任务来源<Select aria-label="任务来源" value={selected} onChange={choose}
            options={[{ label: '全部可用来源', value: '' }, ...requests.filter(v => !v.info).map(({ source }) =>
              ({ value: source.id, label: source.label }))]} /></label>
        </div>
        <div className={s.actions}>{requests.filter(v => v.info).map(({ source, info }) =>
          <span className={s.muted} key={source.id}>{source.label} · {info}</span>)}</div>
        {selected === 'actions' && <span className={s.muted}>仅列出需要人工核对的单台动作。已登记的结论可在「完成」中查看，群控请到群组控制查阅。</span>}
        {showOps && selected === 'ops' && <span className={s.muted}>仅列出我发起的单机命令、批量操作和定时任务。已暂停或需要核对回执的任务在「待处理」中。</span>}
        {!selected && <span className={s.muted}>每个来源最多显示最近 30 条匹配记录。选定一个来源可以翻页。</span>}
        {problems.map(v => <Alert type="warning" key={v.source.id} title={v.source.label + ' · ' + v.error}
          action={<Button onClick={v.reload}>重试读取</Button>} />)}
      </div>
    </Panel>
    <Panel title={'任务记录 · ' + rows.length}>
      {loading && <LoadState state="loading" />}
      {!loading && !rows.length && !problems.length && enabled.length > 0 && (filtered ?
        <NextStep kind="filtered" clear={reset} /> :
        <NextStep kind="empty" message="当前可读取的来源还没有可见任务。可查看我的权限，核对任务来源和对象范围。" action={permissions} />)}
      {state === 'pending' && memory.lastBatch && !loading && !rows.length &&
        enabled.some(v => v.source.id === 'batches' && v.data) &&
        <PageLink to="batches" params={{ batch: memory.lastBatch }} label="查看刚才的群控" />}
      {!enabled.length && <NextStep kind="readonly"
        message={selected ? '选定的任务来源当前不可用。可清空条件，查看其他可用来源。' : '当前没有可读取的任务来源，请核对已安装模块和查看权限。'}
        action={<>{selected && <Button onClick={reset}>清空条件</Button>}{permissions}</>} />}
      {rows.map(({ source, task: v }) => <article className={s.row} key={source.id + v.id} aria-label={v.name}
        data-list-row={source.id + v.id}>
        <div className={s.grow}>
          <strong>{v.name}</strong> · {source.label}
          {v.batch && <div>{batchLabel(v.batch)} · 待发 {v.batch.counts.waiting} 台
            {pendingChecks(v.batch) > 0 && ' · 待核对 ' + pendingChecks(v.batch) + ' 台'}</div>}
          <div><CopyableID value={v.id} label="复制任务编号" /></div>
          <div>创建人 {names.get(v.actor) || <CopyableID value={v.actor} label="复制创建人编号" />} · 更新于 {new Date(v.updatedAt).toLocaleString()}</div>
        </div>
        <span><Tag color={colors[v.state]}>{states[v.state]}</Tag>
          {source.id === 'delivery' && v.status === 'review' ? '执行中或回执未确认' :
            source.id === 'ops' && v.status === 'blocked' ? '已阻断' : status[v.status] ?? v.status}</span>
        <PageLink to={source.id} params={destination(source, v)} label="查看原任务"
          onVisit={() => { memory.lastBatch = source.id === 'batches' ? v.id : undefined }} />
      </article>)}
      {active && <div className={s.actions}>
        <Button disabled={!cursors.length || loading} onClick={() => move(cursors.slice(0, -1))}>上一页</Button>
        <span>第 {cursors.length + 1} 页</span>
        <Button disabled={!active.data?.more || !last || loading}
          onClick={() => last && move([...cursors, { before: last.updatedAt, id: last.id }])}>下一页</Button>
      </div>}
    </Panel>
  </div>
}
