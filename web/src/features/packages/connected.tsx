import { lazy } from 'react'
import { ApiOutlined, DashboardOutlined } from '@ant-design/icons'
import { features as inventory } from './inventory'
import type { Entry } from './core'

export const features: Entry[] = [
  ...inventory,
  { id: 'devices', nodeTarget: ['identity.read'], label: '设备接入', icon: <ApiOutlined />, permission: 'identity.read',
    keywords: ['设备身份', '设备认证', '注册码', '连接状态'], Page: lazy(() => import('../devices/Devices')) },
  { id: 'device-overview', label: '设备总览', searchOnly: true, icon: <DashboardOutlined />,
    keywords: ['跨设备', '待接入', '离线', '读数过期', '未读告警'],
    permission: ['identity.read', 'telemetry.read', 'telemetry.events', 'notices.read'],
    Page: lazy(() => import('../devices/DeviceOverview')), Overview: lazy(() => import('../devices/Overview')) },
]
