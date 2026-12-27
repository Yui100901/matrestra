import { withMQTT } from './with-mqtt'
import { batchWords } from '../../patterns/businessWords'
import { lazy } from 'react'
import { ClusterOutlined } from '@ant-design/icons'
import { projects } from './projects'
import { sensors } from './sensors'
import { scenes } from './scenes'
import type { Entry } from './core'

export const batches: Entry[] = [
  { id: 'batches', label: '群组控制', icon: <ClusterOutlined />, permission: 'batches.read',
    keywords: batchWords,
    Page: lazy(() => import('../batches/Batches')), Overview: lazy(() => import('../batches/Overview')) },
]
export const devices: Entry[] = withMQTT([...sensors, ...batches, ...projects, ...scenes])
export const features = devices
