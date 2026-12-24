import { lazy } from 'react'
import { NodeIndexOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { tasks } from './tasks'

export const engine: Entry[] = [
  tasks,
  { id: 'engine', label: '执行图', icon: <NodeIndexOutlined />, permission: ['engine.read','engine.create'], Page: lazy(() => import('../engine/Graphs')) },
]
export const features: Entry[] = [...engine]
