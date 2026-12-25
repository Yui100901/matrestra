import { lazy } from 'react'
import { FolderOpenOutlined, ControlOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './directory'

export const projects: Entry[] = [
  { id: 'projects', label: '项目工作台', icon: <FolderOpenOutlined />, permission: ['projects.read','projects.create'], Page: lazy(() => import('../projects/Projects')) },
  { id: 'settings', label: '分层配置', keywords: ['项目配置', '环境配置', '空间默认配置'], icon: <ControlOutlined />, permission: ['projects.defaults', 'projects.settings'], Page: lazy(() => import('../projects/Settings')) },
]
export const features: Entry[] = [...base, ...projects]
