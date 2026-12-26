import { lazy } from 'react'
import { ApiOutlined } from '@ant-design/icons'
import { features as inventory } from './inventory'
import type { Entry } from './core'

export const features: Entry[] = [
  ...inventory,
  { id: 'devices', nodeTarget: ['identity.read'], label: '设备接入', icon: <ApiOutlined />, permission: 'identity.read',
    keywords: ['设备身份', '设备认证', '注册码', '连接状态'], Page: lazy(() => import('../devices/Devices')),
    Overview: lazy(() => import('../devices/Overview')) },
]
