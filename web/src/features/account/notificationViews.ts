import type { Account } from '../../api/generated'
import { has } from '../inventory/labels'

// The navigation and the page must resolve the same authorized view. The
// backend independently scopes every subscription, delivery and message.
export function notificationViews(account: Account, params: URLSearchParams) {
  const workflows = has(account, 'projects.read') && has(account, 'engine.read')
  const inbox = workflows || has(account, 'ops.read') ||
    (has(account, 'services.read') && has(account, 'services.manage')) ||
    (has(account, 'projects.read') && has(account, 'delivery.read') && has(account, 'delivery.artifacts')) ||
    (has(account, 'nodes.read') && has(account, 'ssh.read') && has(account, 'ssh.collect'))
  const items = [
    ...(inbox ? [{ key: 'messages', label: '运维消息', keywords: ['站内消息', '服务器告警', '任务结果', ...(workflows ? ['执行链订阅'] : [])] }] : []),
    { key: 'email', label: '我的邮箱', keywords: ['邮箱验证', '通知偏好'] },
    { key: 'history', label: '投递记录', keywords: ['邮件记录'] },
    ...(account.permissions.includes('notifications.manage') ? [{ key: 'channel', label: '发信通道', keywords: ['SMTP'] }] : []),
  ]
  const requested = params.getAll('view')
  const current = requested.length === 1 && items.find(v => v.key === requested[0])
  return { items, active: (current || items[0]!).key }
}
