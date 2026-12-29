import { lazy } from 'react'
import { RobotOutlined } from '@ant-design/icons'
import { features as engine } from './engine'
import { vault } from './resources'
import AssistantDock from '../ai/AssistantDock'
import type { Entry } from './core'

export const assistant: Entry[] = [
  { id: 'ai', label: 'AI 助手', icon: <RobotOutlined />, permission: 'ai.use', AssistantDock, Page: lazy(() => import('../ai/Assistant')) },
]
export const features: Entry[] = [...assistant, ...engine, ...vault]
