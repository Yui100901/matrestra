import { lazy } from 'react'
import { MailOutlined } from '@ant-design/icons'
import { vault } from './resources'
import type { Entry } from './core'

export const mail: Entry[] = [
  { id: 'notifications', label: '通知中心', accountLabel: '我的邮箱', icon: <MailOutlined />, permission: 'notifications.receive',
    keywords: ['邮件通知'], Page: lazy(() => import('../notifications/Notifications')) },
]
export const features: Entry[] = [...vault, ...mail]
