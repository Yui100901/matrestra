import { lazy } from 'react'
import { LockOutlined, LinkOutlined, ApiOutlined } from '@ant-design/icons'
import { features as inventory } from './inventory'
import type { Entry } from './core'

export const features: Entry[] = [
  ...inventory,
  { id: 'devices', label: '设备接入', icon: <ApiOutlined />, permission: 'identity.read', Page: lazy(() => import('../devices/Devices')) },
  { id: 'vault', label: '凭据管理', icon: <LockOutlined />, permission: 'vault.manage', Page: lazy(() => import('../vault/Vault')) },
  { id: 'references', label: '我的引用', icon: <LinkOutlined />, permission: 'vault.use', Page: lazy(() => import('../vault/References')) },
]
