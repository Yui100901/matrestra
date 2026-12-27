import { lazy } from 'react'
import { CloudServerOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as inventory } from './inventory'
import { vault } from './resources'

const SSHNodes = lazy(() => import('../ssh/Connections'))
export const withSSH = (base: Entry[]): Entry[] =>
  [...base.map(entry => entry.id === 'nodes' ? { ...entry, Page: SSHNodes } : entry),
    { id: 'ssh', label: 'SSH 主机连接', permission: 'ssh.read', requires: ['nodes.read'], icon: <CloudServerOutlined />,
      ServiceRuntime: lazy(() => import('../ssh/SystemServices')),
      keywords: ['服务器接入', '指纹核验', '连接凭据', 'systemd'], Page: lazy(() => import('../ssh/Hosts')) }]
export const features: Entry[] = withSSH([...inventory, ...vault])
