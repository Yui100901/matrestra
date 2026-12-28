import { lazy } from 'react'
import { MailOutlined } from '@ant-design/icons'
import { vault } from './resources'
import type { Entry } from './core'

export const mail: Entry[] = [
  { id: 'notifications', label: '通知中心', icon: <MailOutlined />, permission: 'notifications.receive',
    keywords: ['邮件通知', 'SMTP', '邮箱验证', '通知偏好', '投递记录', '站内消息', '服务器告警', '任务结果'], Page: lazy(() => import('../notifications/Notifications')) },
]
export const features: Entry[] = [...vault, ...mail]
