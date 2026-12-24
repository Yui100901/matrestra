import { lazy } from 'react'
import { ClusterOutlined } from '@ant-design/icons'
import { projects } from './projects'
import { features as sensors } from './sensors'
import { scenes } from './scenes'
import type { Entry } from './core'

export const batches: Entry[] = [
  { id: 'batches', label: '群组控制', icon: <ClusterOutlined />, permission: 'batches.read',
    Page: lazy(() => import('../batches/Batches')), Overview: lazy(() => import('../batches/Overview')) },
]
export const features: Entry[] = [...sensors, ...batches, ...projects, ...scenes]
