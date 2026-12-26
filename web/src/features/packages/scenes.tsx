import { lazy } from 'react'
import { ThunderboltOutlined, MobileOutlined } from '@ant-design/icons'
import type { Entry } from './core'

export const scenes: Entry[] = [
  { id: 'clients', label: '控制端应用', icon: <MobileOutlined />, permission: 'clients.read',
    Page: lazy(() => import('../clients/Clients')) },
  { id: 'authorize', label: '确认应用授权', icon: null, permission: '', standalone: true,
    Page: lazy(() => import('../clients/Consent')) },
  { id: 'scenes', label: '场景与操作', icon: <ThunderboltOutlined />, permission: 'scenes.read',
    Page: lazy(() => import('../scenes/Scenes')) },
]
