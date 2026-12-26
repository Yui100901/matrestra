import { lazy } from 'react'
import { UnorderedListOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { canExecute, canReview } from '../account/taskSources'

export const tasks: Entry = {
  id: 'tasks', label: '任务中心', permission: '',
  available: account => canExecute(account) || canReview(account),
  keywords: ['待我审批', '待审批', '独立复核', '审批任务'],
  showOverview: canReview,
  Overview: lazy(() => import('../account/ReviewMetric')),
  icon: <UnorderedListOutlined />, Page: lazy(() => import('../account/Tasks')),
}
