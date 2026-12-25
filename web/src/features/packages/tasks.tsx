import { lazy } from 'react'
import { UnorderedListOutlined } from '@ant-design/icons'
import type { Entry } from './core'

export const tasks: Entry = {
  id: 'tasks', label: '任务中心', permission: ['actions.read', 'engine.read', 'batches.read', 'delivery.build'],
  icon: <UnorderedListOutlined />, Page: lazy(() => import('../account/Tasks')),
}
