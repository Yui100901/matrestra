import { lazy } from 'react'
import { MailOutlined } from '@ant-design/icons'
import { vault } from './resources'
import type { Entry } from './core'

export const mail: Entry[] = [
  { id: 'notifications', label: '邮件通知', icon: <MailOutlined />, permission: 'notifications.receive',
    keywords: ['SMTP', '邮箱验证', '通知偏好', '投递记录'], Page: lazy(() => import('../notifications/Notifications')) },
]
export const features: Entry[] = [...vault, ...mail]
