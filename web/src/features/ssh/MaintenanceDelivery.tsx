import { Alert } from 'antd'
import type { SSHMaintenanceWork } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = { deploy: '部署', backup: '备份', verify: '恢复验证', cleanup: '副本清理' }
const roles: Record<string, string> = { target: '部署目标', source: '源库', storage: '副本存储', verify: '验证库' }
const states: Record<string, string> = {
  configured: '已配置', active: '记录显示已上线', queued: '等待执行', running: '执行中', review: '等待核对', scheduled: '下次计划',
}
const pending = (v: SSHMaintenanceWork) => ['queued', 'running', 'review'].includes(v.status)

export default function MaintenanceDelivery({ items, rows }: {
  items: SSHMaintenanceWork[]; rows: { id: string; name: string }[]
}) {
  const { links } = useNavigation()
  const active = new Set(items.filter(pending).map(v => v.id)).size
  const conflicts = new Set(items.filter(v => v.windowAt).map(v => JSON.stringify([v.projectId, v.service]))).size
  const canVisit = links.some(link => link.id === 'projects')
  return <>
    {(!!active || !!conflicts) && <Alert type="warning"
      title={'有 ' + active + ' 个部署或数据保护作业尚未结束，窗口内有 ' + conflicts + ' 个备份计划到期。'} />}
    <details open={!!active || !!conflicts}>
      <summary>关联部署与数据保护</summary>
      <div className={s.muted}>仅显示当前可见且 SSH 身份一致的记录。上线状态来自部署记录，备份计划显示窗口内首次到期时间，维护不会暂停作业。</div>
      {items.map(v => <div key={JSON.stringify([v.serverId, v.projectId, v.service, v.role, v.kind, v.id])} className={s.row}>
        <div className={s.grow}>
          <strong>{v.project} · {v.service}</strong>
          <div>{rows.find(row => row.id === v.serverId)?.name} · {roles[v.role]}</div>
          <div className={v.windowAt || pending(v) ? s.problem : s.muted}>
            {kinds[v.kind]} · {v.windowAt ? '窗口内首次到期' : states[v.status]}
            {v.at ? ' · ' + new Date(v.windowAt ?? v.at).toLocaleString() : ''}
          </div>
        </div>
        {canVisit && <PageLink to="projects" newTab params={v.kind === 'deploy'
          ? { project: v.projectId, tab: 'delivery', panel: 'deploy', deployment: v.id ?? '' }
          : { project: v.projectId, tab: 'delivery', panel: 'protection', service: v.service }}
          label={v.kind === 'deploy' ? '查看部署记录' : '查看数据保护'} />}
      </div>)}
    </details>
  </>
}
