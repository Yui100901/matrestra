import { lazy } from 'react'
import { ApartmentOutlined } from '@ant-design/icons'
import type { Entry } from './core'

export const scenes: Entry[] = [
  { id: 'scenes', label: '场景与操作', icon: <ApartmentOutlined />, permission: 'scenes.read',
    Page: lazy(() => import('../scenes/Scenes')) },
]
