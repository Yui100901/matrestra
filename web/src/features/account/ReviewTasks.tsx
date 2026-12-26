import { useState } from 'react'
import { Alert, Button, Select, Tag } from 'antd'
import type { ReviewTask } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader, Panel } from '../../ui'
import { useReviews } from './useReviews'
import type { ReviewSource } from './taskSources'
import type { Context } from './Workspace'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = {
  release: '生产发布', rollback: '生产回滚', freeze: '高风险分组冻结', capture: '生产容器打包', restore: '生产容器恢复',
  run_execution_flow: 'AI · 运行纯计算图', inspect_servers: 'AI · 单机巡检', execute_command: 'AI · 固定只读命令',
  'graph.save_draft': 'AI · 保存执行图草稿',
}

function destination(source: ReviewSource, task: ReviewTask): Record<string, string> {
  switch (source.id) {
    case 'release': return { project: task.object, panel: 'releases', release: task.id }
    case 'freeze': return { snapshot: task.id }
    case 'container': return { project: task.object, operation: task.id }
    case 'proposal': return { proposal: task.id }
    case 'control': return { control: task.id }
  }
}

export default function ReviewTasks(props: Context) {
  const { memory } = useNavigation()
  const saved = memory.filters?.reviews
  const [selected, pick] = useState(saved?.source ?? '')
  const [cursors, move] = useState(saved?.cursors ?? [])
  const { requests, enabled, loading, problems, total, reload } = useReviews(props, selected, cursors.at(-1) ?? { before: 0, id: '' })
  const rows = enabled.flatMap(v => v.data?.items.map(task => ({ source: v.source, task })) ?? [])
    .sort((a, b) => b.task.createdAt - a.task.createdAt || b.task.id.localeCompare(a.task.id))
  const active = enabled.find(v => v.source.id === selected)
  const last = active?.data?.items.at(-1)
  useListPosition(memory, !loading, { keyword: '', reviews: { source: selected, cursors } })
  function select(source: string) {
    pick(source)
    move([])
  }
  const count = !loading && enabled.some(v => v.data) ? ' · ' + total + ' 项' : ''
  return <div className={s.stack}>
    <PageHeader title="任务中心" description="仅列出当前可由你独立处理的申请。前往原记录核对影响并完成身份验证。"
      actions={<Button onClick={reload} disabled={loading || !enabled.length}>刷新审批</Button>} />
    <Panel title={'待我审批' + count}>
      <div className={s.stack}>
        <label className={s.field}>审批来源<Select aria-label="审批来源" value={selected} onChange={select}
          options={[{ label: '全部可用来源', value: '' }, ...requests.filter(v => v.allowed).map(({ source }) =>
            ({ value: source.id, label: source.label }))]} /></label>
        {!selected && <span className={s.muted}>显示每个来源最近的 30 条。选择一个来源可翻页。总数包含仅可驳回的申请。</span>}
        {problems.map(v => <Alert type="warning" key={v.source.id}
          title={v.source.label + '读取失败，未计入总数'} description={v.error} action={<Button onClick={v.reload}>重试读取</Button>} />)}
        {!enabled.length && <Alert type="warning" title="原审批来源已不可用" action={<Button onClick={() => select('')}>查看可用来源</Button>} />}
      </div>
      {loading && <LoadState state="loading" />}
      {!loading && !rows.length && !problems.length && enabled.length > 0 &&
        <p className={s.muted}>{cursors.length ? '本页已无待审批事项，请返回上一页。' : '当前没有待你处理的审批。'}</p>}
      {rows.map(({ source, task: v }) => <article key={source.id + v.id} aria-label={v.name} data-list-row={source.id + v.id} className={s.row}>
        <div className={s.grow}>
          <strong>{v.name}</strong> · {kinds[v.kind] ?? source.label}
          <div><CopyableID value={v.id} label="复制申请编号" /></div>
          <div className={s.muted}>创建于 {new Date(v.createdAt).toLocaleString()}
            {v.expiresAt > 0 && ' · 截止 ' + new Date(v.expiresAt).toLocaleString()}</div>
        </div>
        <Tag color={v.canApprove ? 'blue' : 'orange'}>{!v.canApprove ? '仅可驳回' : v.canReject ? '可批准或驳回' : '可批准'}</Tag>
        <PageLink to={source.to} params={destination(source, v)} label={v.canApprove ? '前往审批' : '前往驳回'} />
      </article>)}
      {active && <div className={s.actions}>
        <Button disabled={!cursors.length || loading} onClick={() => move(cursors.slice(0, -1))}>上一页</Button>
        <span>第 {cursors.length + 1} 页</span>
        <Button disabled={!active.data?.more || !last || loading}
          onClick={() => last && move([...cursors, { before: last.createdAt, id: last.id }])}>下一页</Button>
      </div>}
    </Panel>
  </div>
}
