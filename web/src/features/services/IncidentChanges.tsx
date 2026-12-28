import { useState } from 'react'
import { Button, Checkbox, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ServiceIncidentActivity, ServiceIncidentRef } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'
import css from './Monitor.module.css'

export const occurred = (at: number) => new Date(at).toLocaleString()
export const sources: Record<string, string> = {
  ops: '运维任务', engine: '流程运行', build: '构建任务', deployment: '部署记录', containers: '容器操作', services: '探测策略',
}
const labels: Record<string, string> = {
  ...sources, policy: '策略变更', read: '读取文件', write: '分发文件', restore: '恢复文件',
  command: '执行命令', workflow: '执行图', deploy: '部署', instance: '同一实例', response: '处置关联',
  service: '同一服务', host: '仅同一主机', address: '登记地址一致', manual: '手动', scheduled: '定时',
  MANUAL: '手动', CRON: '定时', APP: '应用触发', WEBHOOK: '外部触发', ok: '成功', success: '成功',
  running: '运行中', waiting: '等待中', queued: '排队中', cancelled: '已取消', paused: '已暂停',
  review: '待核对', failed: '失败', partial: '部分失败', blocked: '已阻止', stopped: '已停止', skipped: '已跳过',
  'container.start': '启动容器', 'container.stop': '停止容器', 'container.restart': '重启容器', 'container.deploy': '部署容器',
  'container.restore': '恢复容器', 'container.create': '创建容器', 'container.recreate': '重建容器', 'container.recover': '恢复旧容器',
  systemd: '系统服务', requested: '已请求，结果未知',
  external: '外部作业', missed: '未按时回报', recovered: '已恢复',
}
const label = (value: string) => labels[value] ?? value

function Origin({ item: v }: { item: ServiceIncidentActivity }) {
  if (v.source === 'ops') return <PageLink to="ops" params={{ run: v.id }} label="查看运维任务" />
  if (!v.object) return null
  if (v.source === 'engine') return <PageLink to="engine" params={{ graph: v.object, run: v.id }} label="查看流程运行" />
  if (v.source === 'containers') return v.object.startsWith('server.') ?
    <PageLink to="servers" params={{ server: v.object.slice('server.'.length), tab: 'containers' }} label="查看主机容器" /> :
    <PageLink to="containers" params={{ project: v.object, operation: v.id }} label="查看容器操作" />
  const scope = { project: v.object, tab: 'delivery' }
  if (v.source === 'external' && v.service) return <PageLink to="projects" params={{
    ...scope, panel: 'services', focusService: v.service, externalJob: v.id.split('.')[0] ?? '',
  }} label="查看作业回执" />
  if (v.source === 'build') return <PageLink to="delivery" params={{ ...scope, panel: 'builds', build: v.id }} label="查看构建任务" />
  if (v.source === 'deployment') return <PageLink to="delivery" params={{ ...scope, panel: 'deploy', deployment: v.id }} label="查看部署记录" />
  return null
}

export function Activity({ item: v }: { item: ServiceIncidentActivity }) {
  return <div className={css.target}>
    <div className={s.actions}>
      <Tag color={v.relation === 'host' ? 'orange' : 'blue'}>{label(v.relation)}</Tag>
      <strong className={s.grow}>{v.name}</strong>
      <span>{label(v.status)}</span>
    </div>
    <div className={s.muted}>
      {label(v.kind)} · {label(v.origin)}{v.actor && ' · ' + v.actor} · {occurred(v.at)}
      {v.finishedAt ? v.finishedAt === v.at && v.startedAt !== v.at && ' 结束' : ' 开始'}
    </div>
    {v.source !== 'services' && v.source !== 'systemd' && <div className={s.actions}>
      <CopyableID value={v.id} label="复制关联任务编号" />
      <Origin item={v} />
    </div>}
    {v.evidence.length > 0 && <details>
      <summary>审计证据 · {v.evidence.length} 条</summary>
      {v.evidence.map((e, i) => <div className={s.row} key={i}>
        {occurred(e.at)} · {e.action} · {label(e.outcome)}
      </div>)}
    </details>}
  </div>
}

type Props = {
  client: Client; incident: ServiceIncidentRef; eventAt?: number; canHost: boolean
}

export default function IncidentChanges({ client, incident, eventAt, canHost }: Props) {
  const [minutes, windowSize] = useState(30)
  const [host, broaden] = useState(false)
  const [pages, move] = useState<string[]>([])
  const query = useQuery(client, 'serviceIncidentChanges', {
    ...incident, minutes, eventAt, host: canHost && host, cursor: pages.at(-1),
  })
  const page = query.data
  return <section className={s.stack} aria-label="附近变更">
    <div className={s.actions}>
      <strong className={s.grow}>附近变更</strong>
      <Select aria-label="变更时间范围" value={minutes} options={[
        { value: 10, label: '前后 10 分钟' }, { value: 30, label: '前后 30 分钟' },
        { value: 120, label: '前后 2 小时' }, { value: 1440, label: '前后 24 小时' },
      ]} onChange={value => { windowSize(value); move([]) }} />
      {canHost && <Checkbox checked={host} onChange={e => { broaden(e.target.checked); move([]) }}>
        包含同一主机的其他变更
      </Checkbox>}
    </div>
    <div className={s.muted}>
      {eventAt ? '以所选事件为中心。' : '以首次异常为中心。'}时间接近不能证明故障原因。
      {page && <div>{occurred(page.from)} 至 {occurred(page.to)}</div>}
    </div>
    {query.error ? <div role="alert" className={s.actions}>{query.error}
      <Button onClick={() => { move([]); query.reload() }}>重新查询变更</Button>
    </div> : !page ? <span role="status">正在查找可见变更…</span> : <>
      {page.items.length === 0 && <div className={s.muted}>此时间范围内没有可见的相关变更。</div>}
      {page.items.map(v => <Activity key={v.source + '/' + v.id} item={v} />)}
      {(pages.length > 0 || page.next) && <div className={s.actions}>
        <Button disabled={!pages.length} onClick={() => move(pages.slice(0, -1))}>上一页变更</Button>
        <span>第 {pages.length + 1} 页</span>
        <Button disabled={!page.next} onClick={() => page.next && move([...pages, page.next])}>下一页变更</Button>
      </div>}
    </>}
  </section>
}
