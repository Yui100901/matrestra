import { actionWords } from '../../patterns/businessWords'
import { lazy } from 'react'
import { DashboardOutlined, SendOutlined, BellOutlined } from '@ant-design/icons'
import { features as connected } from './connected'
import type { Entry } from './core'

export const telemetry: Entry[] = [
  { id: 'inbox', label: '通知与告警', icon: <BellOutlined />, keywords: ['站内通知', '告警订阅', '未读', '收件箱'],
    stopImpact: {
      module: 'events', labels: { event_windows: '告警窗口', event_subscriptions: '订阅' },
      note: '其他空间也会停用。重新启用后，管理员需逐项恢复窗口，订阅者需自行重新确认。停用期间不补发。',
    },
    permission: ['notices.read', 'events.read'], Page: lazy(() => import('../telemetry/Center')) },
  { id: 'telemetry', nodeTarget: ['telemetry.read', 'telemetry.events', 'notices.read'], label: '设备观测', icon: <DashboardOutlined />,
    keywords: ['遥测', '读数', '属性上报', '采样历史', '多设备对比'],
    permission: ['telemetry.read', 'telemetry.events', 'notices.read'], Page: lazy(() => import('../telemetry/Telemetry')) },
]
export const actions: Entry[] = [
  { id: 'actions', nodeTarget: ['actions.read'], label: '设备动作', icon: <SendOutlined />, permission: 'actions.read',
    keywords: actionWords,
    GatewaySettings: lazy(() => import('../actions/GatewaySettings')),
    Page: lazy(() => import('../actions/Actions')), Overview: lazy(() => import('../actions/Overview')) },
]
export const sensors: Entry[] = [...connected, ...telemetry, ...actions]
export const features = sensors
