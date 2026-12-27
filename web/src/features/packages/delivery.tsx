import { lazy } from 'react'
import { BranchesOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { features as base } from './ssh'
import { projects } from './projects'
import { engine } from './engine-projects'

export const delivery: Entry[] = [
  { id: 'delivery', label: '项目交付', icon: <BranchesOutlined />, permission: ['delivery.read'], requires: ['projects.read'],
    keywords: ['项目执行链', '项目服务', '项目服务器', '代码与构建', '项目仓库', '构建配置', '变更触发', '产物与部署', '产物台账', '跨机部署', '生产审批', '项目向导', '作业迁移'],
    ProjectPanel: lazy(() => import('../delivery/DeliveryFlow')),
    ProjectSummary: lazy(() => import('../delivery/ProjectSummary')),
    Page: lazy(() => import('../projects/Projects')) },
]
export const features: Entry[] = [...base, ...projects, ...engine, ...delivery]
