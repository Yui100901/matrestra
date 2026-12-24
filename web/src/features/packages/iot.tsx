import { lazy } from 'react'
import { ClusterOutlined } from '@ant-design/icons'
import { projects } from './projects'
import { features as sensors } from './sensors'
import { scenes } from './scenes'
import type { Entry } from './core'
import { tasks } from './tasks'

export const batches: Entry[] = [
  { id: 'batches', label: '群组控制', icon: <ClusterOutlined />, permission: 'batches.read',
    keywords: ['群控', '群体控制', '批量控制', '批量设备动作'],
    Page: lazy(() => import('../batches/Batches')), Overview: lazy(() => import('../batches/Overview')) },
]
export const devices: Entry[] = [...sensors, ...batches, ...projects, ...scenes]
export const features: Entry[] = [...devices, tasks]
