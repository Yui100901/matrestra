import { lazy } from 'react'
import { ContainerOutlined, DatabaseOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './delivery'

export const containers: Entry[] = [
  // Mirror the read gate in containers/app/admission.go before loading
  // the page. The server still checks all four grants on the same project.
  { id: 'containers', label: '容器管理', keywords: ['容器与应用迁移', 'Docker', '容器启停'], icon: <ContainerOutlined />, permission: 'containers.read',
    ServerPanel: lazy(() => import('../containers/ServerDocker')),
    ProjectPanel: lazy(() => import('../containers/Containers').then(m => ({ default: m.ProjectView }))),
    requires: ['projects.read', 'delivery.read', 'delivery.artifacts'], Page: lazy(() => import('../containers/Containers')) },
  { id: 'images', label: '镜像管理', keywords: ['Docker', '镜像仓库', '镜像导入', '镜像导出', '镜像分发'], icon: <DatabaseOutlined />, permission: 'containers.read',
    requires: ['projects.read', 'delivery.read', 'delivery.artifacts'], Page: lazy(() => import('../containers/Images')) },
]
export const features: Entry[] = [...base, ...containers]
