import { lazy } from 'react'
import { PartitionOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './ssh'
import { has } from '../inventory/labels'
import { services } from './services'
import { logs } from './logs'
import { calendar } from './calendar'

export const ops: Entry[] = [
  { id: 'ops', label: '分批运维', icon: <PartitionOutlined />, permission: ['ops.read'],
    showOverview: account => account.scoped.includes('nodes.read'),
    Overview: lazy(() => import('../ops/Overview')),
    serverTerminal: {
      label: '模拟终端', keywords: ['广播命令', '群体命令', '多机命令'],
      available: account => ['nodes.read', 'ops.command', 'ssh.use'].every(point => has(account, point)),
      Page: lazy(() => import('../ops/ServerTerminal')),
    },
    ServerConfigFiles: lazy(() => import('../ops/ServerConfigFiles')),
    HostCommands: lazy(() => import('../ops/HostCommands')), Page: lazy(() => import('../ops/Ops')) },
]
export const features: Entry[] = [...base, ...services, ...logs, ...ops, calendar]
