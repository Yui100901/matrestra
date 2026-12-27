import { lazy } from 'react'
import { ContainerOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './delivery'

export const containers: Entry[] = [
  // Mirror the read gate in containers/app/admission.go before loading
  // the page. The server still checks all four grants on the same project.
  { id: 'containers', label: '容器管理', keywords: ['容器与应用迁移', 'Docker', '镜像管理'], icon: <ContainerOutlined />, permission: 'containers.read',
    ProjectPanel: lazy(() => import('../containers/Containers').then(m => ({ default: m.ProjectView }))),
    requires: ['projects.read', 'delivery.read', 'delivery.artifacts'], Page: lazy(() => import('../containers/Containers')) },
]
export const features: Entry[] = [...base, ...containers]
