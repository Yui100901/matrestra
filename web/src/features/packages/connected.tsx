import { lazy } from 'react'
import { ApiOutlined } from '@ant-design/icons'
import { features as inventory } from './inventory'
import type { Entry } from './core'

export const features: Entry[] = [
  ...inventory,
  { id: 'devices', nodeTarget: ['identity.read'], label: '设备接入', icon: <ApiOutlined />, permission: 'identity.read', Page: lazy(() => import('../devices/Devices')) },
]
