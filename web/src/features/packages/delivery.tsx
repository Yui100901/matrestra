import { lazy } from 'react'
import { BranchesOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './ssh'
import { projects } from './projects'
import { engine } from './engine-projects'

export const delivery: Entry[] = [
  { id: 'delivery', label: '项目交付', icon: <BranchesOutlined />, permission: ['delivery.read'], Page: lazy(() => import('../delivery/Delivery')) },
]
export const features: Entry[] = [...base, ...projects, ...engine, ...delivery]
