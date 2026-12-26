import { actionWords } from '../../patterns/businessWords'
import { lazy } from 'react'
import { DashboardOutlined, ControlOutlined, BellOutlined } from '@ant-design/icons'
import { features as connected } from './connected'
import { tasks } from './tasks'
import type { Entry } from './core'

export const telemetry: Entry[] = [
  { id: 'inbox', label: '通知与告警', icon: <BellOutlined />, keywords: ['站内通知', '告警订阅', '未读', '收件箱'],
    permission: ['notices.read', 'events.read'], Page: lazy(() => import('../telemetry/Center')) },
  { id: 'telemetry', nodeTarget: ['telemetry.read', 'telemetry.events', 'notices.read'], label: '设备观测', icon: <DashboardOutlined />,
    keywords: ['遥测', '读数', '属性上报', '采样历史', '多设备对比'],
    permission: ['telemetry.read', 'telemetry.events', 'notices.read'], Page: lazy(() => import('../telemetry/Telemetry')) },
]
export const actions: Entry[] = [
  { id: 'actions', nodeTarget: ['actions.read'], label: '设备动作', icon: <ControlOutlined />, permission: 'actions.read',
    keywords: actionWords,
    Page: lazy(() => import('../actions/Actions')), Overview: lazy(() => import('../actions/Overview')) },
]
export const sensors: Entry[] = [...connected, ...telemetry, ...actions]
export const features: Entry[] = [...sensors, tasks]
