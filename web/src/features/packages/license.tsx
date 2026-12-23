import { lazy } from 'react'
import { AppstoreOutlined, SafetyCertificateOutlined } from '@ant-design/icons'
import { features as connected } from './connected'
import type { Entry } from './core'

export const features: Entry[] = [
  ...connected,
  { id: 'products', label: '产品与版本', icon: <AppstoreOutlined />, permission: ['products.read', 'products.create'], Page: lazy(() => import('../products/Products')) },
  { id: 'licenses', label: '商业许可', icon: <SafetyCertificateOutlined />, permission: 'licenses.read', Page: lazy(() => import('../licenses/Licenses')) },
]
