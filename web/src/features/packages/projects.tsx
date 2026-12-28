import { lazy } from 'react'
import { FolderOpenOutlined, ControlOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './directory'

export const projects: Entry[] = [
  { id: 'projects', label: '项目管理', keywords: ['项目工作台', '项目变量', '环境变量'], icon: <FolderOpenOutlined />, permission: ['projects.read','projects.create'],
    ServerProjects: lazy(() => import('../projects/ServerProjects')), Page: lazy(() => import('../projects/Projects')) },
  { id: 'settings', label: '全局变量', keywords: ['系统设置', '空间默认值', '全局配置'], icon: <ControlOutlined />, permission: 'projects.defaults', Page: lazy(() => import('../projects/Settings')) },
]
export const features: Entry[] = [...base, ...projects]
