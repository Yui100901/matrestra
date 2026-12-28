import { Tag } from 'antd'
import type { LogSummary } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import ResourceName from '../../patterns/ResourceName'
import { labels, locationName, named } from './sources'
import { SavedRun, useSavedRuns } from './RunTarget'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

export const collection: Record<string, string> = {
  pending: '尚未采集', ok: '采集成功', offline: '来源离线', failed: '采集失败',
  denied: '采集授权失效', disabled: '已停用', unavailable: '来源模块不可用',
}
const hint: Record<string, string> = {
  pending: '查看日志或发起检索后才会采集。', offline: '请检查主机状态和网络，再重试采集。',
  failed: '请核对采集位置与读取条件，再重试采集。', denied: '请由来源管理员核对目标权限与连接凭据，重新授权后再试。',
  unavailable: '请联系管理员核对来源模块。', disabled: '启用采集后才可查看记录。',
}
const when = (at: number) => new Date(at).toLocaleString()

export function Activity({ item, detail }: { item: LogSummary; detail?: boolean }) {
  const state = item.collectionState
  const color = state === 'ok' ? 'green' : ['pending', 'disabled'].includes(state) ? undefined : 'orange'
  return <>
    <div className={s.actions}>
      {item.follow && <Tag color="blue">后台自动采集</Tag>}
      {!!item.retentionDays && <Tag>留存 {item.retentionDays} 天</Tag>}
      <Tag color={color}>{collection[state] ?? '待核对'}</Tag>
      {item.collectedAt && <span className={s.muted}>最近采集 {when(item.collectedAt)}</span>}
      {item.attemptedAt && state !== 'ok' && <span className={s.muted}>最近尝试 {when(item.attemptedAt)}</span>}
    </div>
    {detail && hint[state] && <div className={s.muted}>{state === 'pending' && item.follow ? '等待后台首次采集。' : hint[state]}</div>}
  </>
}

export function Description({ item, batch, detail }: {
  item: LogSummary; batch: ReturnType<typeof useSavedRuns>; detail?: boolean
}) {
  return <div className={s.grow}>
    {detail ? <strong>{item.name}</strong> : <ResourceName to="logs" name={item.name} params={{ source: item.id }} />} · {labels[item.kind]}
    {item.selector && <div className={s.code}>
      {item.kind === 'container' && (named(item.selector) ? '跟随同名容器 · ' : '固定容器 · ')}
      {locationName(item.selector)}
    </div>}
    <div className={s.muted}>目标 <CopyableID value={item.target} label="复制采集目标编号" /></div>
    {item.kind === 'task' && <SavedRun target={item.target} batch={batch} />}
    {item.kind === 'device' && item.available && item.canFilter && <div>执行图引用 <CopyableID value={item.id + '@' + item.revision} label="复制日志源及修订" />
      {item.notifyCollector && <Tag>采集人接收通知</Tag>}</div>}
    <Activity item={item} detail={detail} />
  </div>
}

export function SourceDetail({ item, client, account }: Pick<Context, 'client' | 'account'> & { item: LogSummary }) {
  const batch = useSavedRuns({ client, account }, [item])
  return <div className={s.stack}>
    <div className={s.row}><Description item={item} batch={batch} detail /></div>
    <div className={s.actions}>
      日志源 <CopyableID value={item.id} label="复制日志源编号" /> · 修订 {item.revision}
      {item.projectId && item.deploymentId && <PageLink to="projects" params={{ project: item.projectId, tab: 'delivery', panel: 'services' }} label="项目服务" />}
      {item.kind === 'service' && item.collectionState !== 'unavailable' && account.scoped.includes('services.read') &&
        <PageLink to="services" params={{ service: item.target }} label="查看服务" />}
    </div>
  </div>
}
