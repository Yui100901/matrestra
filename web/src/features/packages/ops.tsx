import { lazy } from 'react'
import { ControlOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './ssh'
import { services } from './services'
import { logs } from './logs'
import { calendar } from './calendar'

export const ops: Entry[] = [
  { id: 'ops', label: '分批运维', icon: <ControlOutlined />, permission: ['ops.read'], Page: lazy(() => import('../ops/Ops')) },
]
export const features: Entry[] = [...base, ...services, ...logs, ...ops, calendar]
