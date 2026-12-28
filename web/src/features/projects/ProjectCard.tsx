import { Button, Dropdown, Tag } from 'antd'
import { ApartmentOutlined, BranchesOutlined, CloudOutlined, FolderOpenOutlined, MoreOutlined } from '@ant-design/icons'
import { runStatus } from '../../patterns/runStatus'
import type { GraphSummary, Project } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import s from './Collection.module.css'

const activities: Record<string, string> = { build: '构建', deployment: '部署' }
const issues: Record<string, string> = {
  failed: '部署失败', timeout: '部署超时', review: '部署待核对', health_failed: '发布健康检查失败', health_unknown: '发布健康结果未知',
}
const statuses: Record<string, string> = {
  success: '成功', failed: '失败', running: '执行中', pending: '等待执行', queued: '排队中', review: '待核对',
  paused: '已暂停', cancelled: '已取消', skipped: '已跳过', timeout: '超时',
}

export type ProjectAction = 'edit' | 'delete'

export default function ProjectCard({ project, chains, manage, busy, open, action }: {
  project: Project; chains?: GraphSummary[]; manage: boolean; busy: boolean; open: () => void; action: (key: ProjectAction) => void
}) {
  const { id, name, description, card, updatedAt } = project
  const delivery = card?.delivery
  const match = card?.match
  const status = delivery?.latestStatus
  const latest = chains?.reduce<GraphSummary | undefined>((prev, graph) =>
    graph.recent && (!prev?.recent || graph.recent.startedAt > prev.recent.startedAt) ? graph : prev, undefined)
  return <article aria-label={name} key={id} className={s.project} data-list-row={id}
    onClick={e => {
      if (!busy && e.currentTarget.contains(e.target as Element) &&
        !(e.target as Element).closest('a,button,[role=menuitem]') && !window.getSelection()?.toString()) open()
    }}>
    <div className={s.top}>
      <span className={s.avatar} aria-hidden="true"><FolderOpenOutlined /></span>
      <button className={s.open} disabled={busy} onClick={open}>{name}</button>
      {manage && <Dropdown trigger={['click']} placement="bottomRight" menu={{
        items: [{ key: 'edit', label: '编辑项目信息' },
          { key: 'delete', label: '预览删除', danger: true }],
        onClick: ({ key }) => action(key as ProjectAction),
      }}>
        <Button aria-label={'更多操作 · ' + name} disabled={busy} type="text" icon={<MoreOutlined />} />
      </Dropdown>}
    </div>
    {match ? <div className={s.description}><PageLink to="projects"
      params={{ project: id, tab: 'delivery', panel: 'services', focusService: match.service }}
      label={(match.issue ? issues[match.issue] || '服务异常' : '匹配服务') + ' · ' + match.name} /></div> :
      <p className={s.description}>{description || '暂无项目说明'}</p>}
    <div className={s.metrics}>
      <span><CloudOutlined aria-hidden />环境 {card?.environments ?? 0} 个</span>
      {delivery && <span><BranchesOutlined aria-hidden />仓库 {delivery.repositories} 个</span>}
      {chains && <span><ApartmentOutlined aria-hidden />执行链 {chains.length} 条</span>}
    </div>
    {delivery && <div className={s.activity}>
      {latest?.recent && latest.recent.startedAt >= (delivery.latestAt ?? 0) ?
        <><span className={s.last} title={latest.name}>{latest.name}</span>
          <Tag color={latest.recent.status === 'success' ? 'success' : latest.recent.status === 'failed' ? 'error' : 'default'}>
            {runStatus(latest.recent.status)}
          </Tag></> : status && delivery.latestKind ? <Tag title={delivery.latestAt ? new Date(delivery.latestAt).toLocaleString() : undefined}
        color={status === 'success' ? 'success' : status === 'failed' ? 'error' : 'default'}>
        {activities[delivery.latestKind]} · {delivery.latestKind === 'deployment' && status === 'pending' ?
          '待部署' : statuses[status] ?? '待查看'}
      </Tag> : <span>尚无运行记录</span>}
    </div>}
    <div className={s.meta}>
      <CopyableID value={id} label="复制项目编号" />
      <span>{updatedAt ? '更新于 ' + new Date(updatedAt).toLocaleDateString('zh-CN') : '未记录更新时间'}</span>
    </div>
  </article>
}
