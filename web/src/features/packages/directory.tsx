import { lazy } from 'react'
import { DatabaseOutlined } from '@ant-design/icons'
import type { Entry } from './core'

export const features: Entry[] = [
  { id: 'catalog', label: '资源目录', icon: <DatabaseOutlined />, permission: 'catalog.read', Page: lazy(() => import('../inventory/Catalog')) },
]
