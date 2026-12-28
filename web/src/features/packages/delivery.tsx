import { lazy } from 'react'
import { BranchesOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './ssh'
import { projects } from './projects'
import { engine } from './engine-projects'

export const delivery: Entry[] = [
  { id: 'delivery', label: '项目交付', icon: <BranchesOutlined />, permission: ['delivery.read'], requires: ['projects.read'],
    keywords: ['项目执行链', '项目服务', '项目仓库', '构建与部署', '变更触发', '产物登记', '作业迁移'],
    ServerPanel: lazy(() => import('../delivery/DeliveryHosts')),
    ModuleSettings: lazy(() => import('../delivery/GitNetworks')),
    ServicePortal: lazy(() => import('../delivery/ServicePortal')),
    ProjectPanel: lazy(() => import('../delivery/DeliveryFlow')),
    ExecutionSettings: lazy(() => import('../delivery/ExecutionSettings')),
    ProjectSummary: lazy(() => import('../delivery/ProjectSummary')),
    InitialResources: lazy(() => import('../delivery/InitialResources')),
    Page: lazy(() => import('../projects/Projects')) },
]
export const features: Entry[] = [...base, ...projects, ...engine, ...delivery]
