import { lazy } from 'react'
import { DashboardOutlined, ControlOutlined } from '@ant-design/icons'
import { features as connected } from './connected'
import type { Entry } from './core'

export const telemetry: Entry[] = [
  { id: 'telemetry', nodeTarget: ['telemetry.read', 'telemetry.events', 'notices.read'], label: '设备观测', icon: <DashboardOutlined />,
    permission: ['telemetry.read', 'telemetry.events', 'notices.read'], Page: lazy(() => import('../telemetry/Telemetry')) },
]
export const actions: Entry[] = [
  { id: 'actions', nodeTarget: ['actions.read'], label: '设备动作', icon: <ControlOutlined />, permission: 'actions.read',
    Page: lazy(() => import('../actions/Actions')) },
]
export const features: Entry[] = [...connected, ...telemetry, ...actions]
