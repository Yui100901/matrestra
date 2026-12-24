import { lazy } from 'react'
import { FileSearchOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './services'

export const logs: Entry[] = [
  { id: 'logs', label: '统一日志', icon: <FileSearchOutlined />, permission: ['logs.read','logs.create'], Page: lazy(() => import('../logs/Logs')) },
]
export const features: Entry[] = [...base, ...logs]
