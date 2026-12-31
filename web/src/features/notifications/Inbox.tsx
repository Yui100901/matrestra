import { useState } from 'react'
import { Alert, Button, Checkbox, Select, Tag } from 'antd'
import type { NotificationInboxQuery, NotificationItem, NotificationSubscription } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { useInbox } from './useInbox'
import { WorkflowRules } from './WorkflowRules'
import s from '../../patterns/Fields.module.css'

const sourceNames = { connection: '服务器离线与恢复', mounts: '挂载容量', operations: '运维任务', incidents: '故障待办', externalJobs: '外部作业', workflows: '执行链' }
const workflowTitles: Record<string, string> = {
  success: '执行链成功', recovered: '执行链已恢复', failed: '执行链失败', partial: '执行链部分失败',
  timeout: '执行链超时', review: '执行结果待核对', cancelled: '执行链已取消',
}
const levelNames: Record<string, string> = { normal: '一般', warning: '警告', failure: '故障' }
const outcomes: Record<string, string> = {
  success: '运维任务成功', failed: '运维任务失败', blocked: '运维任务已阻止', review: '运维结果待核对', paused: '运维任务已暂停',
}
const levels = Object.entries(levelNames).map(([value, label]) => ({ value, label }))
const size = 8

function title(v: NotificationItem) {
  if (v.source === 'workflows') return workflowTitles[v.kind] ?? '执行链结果'
  if (v.source === 'operations') return outcomes[v.kind] ?? '运维任务'
  if (v.source === 'incidents') return '服务故障已转交给我'
  if (v.source === 'externalJobs') return v.kind === 'recovered' ? '外部作业已恢复' : v.kind === 'failed' ? '外部作业执行失败' : '外部作业逾期未报'
  if (v.source === 'mounts') return v.kind === 'high' ? '挂载容量告警' : '挂载容量恢复'
  if (v.kind === 'recovered') return '服务器连接已恢复'
  return v.kind === 'timeout' ? '服务器采集超时' : '服务器离线'
}

function Summary({ item: v }: { item: NotificationItem }) {
  if (v.source === 'externalJobs' && v.due) {
    const at = new Date(v.due)
    try { return <div className={s.muted}>计划时间 {at.toLocaleString('zh-CN', { timeZone: v.timeZone })} · {v.timeZone}</div> }
    catch { return <div className={s.muted}>计划时间 {at.toISOString()}</div> }
  }
  if (v.source === 'operations') return <div className={s.muted}>
    共 {v.targets} 台
    {!!v.failed && <> · 失败 {v.failed} 台</>}
    {!!v.unconfirmed && <> · 待核对 {v.unconfirmed} 台</>}
    {!!v.pending && <> · 待执行 {v.pending} 台</>}
    {!!v.stopped && <> · 已终止 {v.stopped} 台</>}
  </div>
  if (v.source === 'mounts') return <div className={s.muted}>
    <code>{v.mount}</code> · 已用 {(v.usage ?? 0).toFixed(1)}% · {v.kind === 'high' ? '告警' : '恢复'}阈值 {v.threshold}%
  </div>
  return null
}

function Destination({ item: v, onVisit }: { item: NotificationItem; onVisit?: () => void }) {
  if (v.source === 'workflows' && v.graphId) return <PageLink to="engine" label="查看流程运行"
    params={{ graph: v.graphId, run: v.target }} onVisit={onVisit} />
  if (v.source === 'externalJobs' && v.projectId && v.service) return <PageLink to="projects" label="查看外部作业"
    params={{ project: v.projectId, tab: 'delivery', panel: 'services', focusService: v.service, externalJob: v.target }} onVisit={onVisit} />
  if (v.source === 'operations') return <PageLink to="ops" label="查看任务" params={{ run: v.target }} onVisit={onVisit} />
  if (v.source === 'incidents') return <PageLink to="services" label="处理故障"
    params={{ service: v.target, incident: v.incidentId ?? '' }} onVisit={onVisit} />
  return <PageLink to="servers" label="查看监控" params={{ server: v.target, tab: 'metrics' }} onVisit={onVisit} />
}

export default function Inbox(props: Context) {
  const { client } = props
  const [query, filter] = useState<NotificationInboxQuery>({})
  const [page, jump] = useState(1)
  const [settings, toggle] = useState(false)
  const { data, error, reload } = useInbox(props, { ...query, workflowChoices: settings || undefined })
  const action = useAction()
  const sources = Object.entries(sourceNames).filter(([key]) => data?.sources.includes(key))
    .map(([value, label]) => ({ value: value as keyof typeof sourceNames, label }))
  const pages = Math.max(1, Math.ceil((data?.items.length ?? 0) / size))
  const current = Math.min(pages, page)
  const shown = data?.items.slice((current - 1) * size, current * size) ?? []
  const unread = shown.filter(v => !v.readAt).map(v => v.id)
  function change(q: NotificationInboxQuery) {
    jump(1)
    filter(q)
    action.clear()
  }
  function mark(ids: string[]) {
    void action.run(async () => {
      try { await client.call('notificationRead', { ids, query }) }
      finally { reload() }
    })
  }
  function subscribe(p: NotificationSubscription) {
    void action.run(async () => {
      try {
        await client.call('notificationSubscription', p)
        change({})
      } finally { reload() }
    })
  }
  const p = data?.subscription
  if (data && !sources.length) return <Panel title="站内消息" extra={<Button onClick={reload}>刷新消息</Button>}>
    <span className={s.muted}>当前没有可读取的运维消息来源。</span>
  </Panel>
  return <Panel title="站内消息" extra={<div className={s.actions}>
    {data && <Status tone={data.unread ? 'warning' : 'neutral'}>{data.unread} 条未读 · 共 {data.total} 条</Status>}
    <Button aria-expanded={settings} onClick={() => toggle(!settings)}>站内订阅</Button>
    <Button onClick={() => { action.clear(); reload() }}>刷新消息</Button>
  </div>}>
    <div className={s.stack}>
      {(error || action.error) && <Alert type="error" showIcon title={error || action.error} />}
      {settings && p && <div className={s.note}>
        <div className={s.actions}>
          <strong>订阅级别</strong>
          <Select aria-label="订阅级别" disabled={action.busy} value={p.minimum} onChange={minimum => subscribe({ ...p, minimum, workflows: undefined })}
            options={[{ value: 'normal', label: '全部级别' }, { value: 'warning', label: '警告及故障' }, { value: 'failure', label: '仅故障' }]} />
          {sources.map(({ value, label }) => value !== 'workflows' && <Checkbox key={value} disabled={action.busy} checked={p[value]}
            onChange={e => subscribe({ ...p, [value]: e.target.checked, workflows: undefined })}>{label}</Checkbox>)}
        </div>
        <div className={s.muted}>更改立即保存，只影响站内消息。重新订阅可查看来源仍保留的记录。</div>
        {!!data?.workflowChoices?.length && <WorkflowRules choices={data.workflowChoices} subscription={p} busy={action.busy}
          save={workflows => subscribe({ ...p, workflows })} />}
      </div>}
      <div className={s.actions}>
        <Select aria-label="消息来源" disabled={action.busy} value={query.source ?? ''} onChange={source => change({ ...query, source })}
          options={[{ value: '', label: '全部来源' }, ...sources]} />
        <Select aria-label="消息级别" disabled={action.busy} value={query.level ?? ''} onChange={level => change({ ...query, level })}
          options={[{ value: '', label: '全部级别' }, ...levels]} />
        <Select aria-label="阅读状态" disabled={action.busy} value={query.state ?? ''} onChange={state => change({ ...query, state })}
          options={[{ value: '', label: '全部状态' }, { value: 'unread', label: '未读' }, { value: 'read', label: '已读' }]} />
        {!!unread.length && <Button disabled={action.busy} onClick={() => mark(unread)}>本页标为已读</Button>}
      </div>
      {!data && !error && <span role="status" className={s.muted}>正在读取消息</span>}
      {data && !shown.length && <span className={s.muted}>暂无匹配的站内消息</span>}
      <div>
        {shown.map(v => <div key={v.id} className={s.row}>
          <div className={s.grow}>
            <div className={s.actions}>
              <Tag color={v.level === 'failure' ? 'red' : v.level === 'warning' ? 'orange' : 'green'}>{levelNames[v.level]}</Tag>
              {v.readAt ? <span className={s.muted}>{title(v)}</span> : <strong>{title(v)}</strong>}
              <span className={s.muted}>{new Date(v.at).toLocaleString('zh-CN')}</span>
            </div>
            <div>{v.name}</div>
            <Summary item={v} />
          </div>
          <div className={s.actions}>
            {v.readAt ? <span className={s.muted}>已读</span> :
              <Button disabled={action.busy} onClick={() => mark([v.id])}>标为已读</Button>}
            <Destination item={v} onVisit={v.readAt ? undefined : () => mark([v.id])} />
          </div>
        </div>)}
      </div>
      {data && !!shown.length && <div className={s.actions}>
        {pages > 1 && <>
          <Button disabled={current <= 1} onClick={() => jump(current - 1)}>上一页</Button>
          <span>第 {current} / {pages} 页</span>
          <Button disabled={current >= pages} onClick={() => jump(current + 1)}>下一页</Button>
        </>}
        <span className={s.muted}>按当前订阅显示最近 200 条可见消息，筛选后有 {data.items.length} 条</span>
      </div>}
    </div>
  </Panel>
}
