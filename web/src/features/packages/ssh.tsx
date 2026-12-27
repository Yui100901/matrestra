import { lazy } from 'react'
import type { Entry } from './core'
import { features as inventory } from './inventory'
import { vault } from './resources'

export const withSSH = (base: Entry[]): Entry[] =>
  base.map(entry => entry.id === 'servers' ? {
    ...entry,
    ServerMonitoring: lazy(() => import('../ssh/ServerMonitoring')),
    ServerAccess: lazy(() => import('../ssh/Connections')),
    ServiceRuntime: lazy(() => import('../ssh/SystemServices')),
    keywords: [...entry.keywords ?? [], 'SSH 主机连接', '指纹核验', '连接凭据', 'systemd'],
  } : entry)
export const features: Entry[] = withSSH([...inventory, ...vault])
