import { lazy } from 'react'
import { LockOutlined, LinkOutlined } from '@ant-design/icons'
import { features as connected } from './connected'
import type { Entry } from './core'

export const vault: Entry[] = [
  { id: 'vault', label: '凭据管理', icon: <LockOutlined />, permission: 'vault.manage', Page: lazy(() => import('../vault/Vault')) },
  { id: 'references', label: '我的引用', accountLabel: '我的凭据引用', icon: <LinkOutlined />, permission: 'vault.use', Page: lazy(() => import('../vault/References')) },
]
export const features: Entry[] = [...connected, ...vault]
