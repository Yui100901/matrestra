import { lazy } from 'react'
import { ContainerOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './delivery'

export const containers: Entry[] = [
  { id: 'containers', label: '容器与应用迁移', icon: <ContainerOutlined />, permission: ['containers.read'], Page: lazy(() => import('../containers/Containers')) },
]
export const features: Entry[] = [...base, ...containers]
