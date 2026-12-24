import { lazy } from 'react'
import { CalendarOutlined } from '@ant-design/icons'
import type { Entry } from './core'

export const calendar: Entry = {
  id: 'calendar', label: '计划周历', permission: ['engine.read', 'services.read', 'ops.read'],
  icon: <CalendarOutlined />, Page: lazy(() => import('../account/Calendar')),
}
