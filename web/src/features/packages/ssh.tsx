import { lazy } from 'react'
import type { Entry } from './core'
import { features as inventory } from './inventory'
import { vault } from './resources'

const SSHNodes = lazy(() => import('../ssh/Connections'))
export const withSSH = (base: Entry[]): Entry[] =>
  base.map(entry => entry.id === 'nodes' ? { ...entry, Page: SSHNodes,
    alias: { module: 'ssh', href: '/console/ssh', requires: ['nodes.read', 'ssh.read'] },
  } : entry)
export const features: Entry[] = withSSH([...inventory, ...vault])
