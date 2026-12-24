import { lazy } from 'react'
import { FolderOpenOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './directory'

export const projects: Entry[] = [
  { id: 'projects', label: '项目工作台', icon: <FolderOpenOutlined />, permission: ['projects.read','projects.create'], Page: lazy(() => import('../projects/Projects')) },
]
export const features: Entry[] = [...base, ...projects]
