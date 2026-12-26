import { lazy } from 'react'
import { ApartmentOutlined, HddOutlined, DeploymentUnitOutlined } from '@ant-design/icons'
import { features as directory } from './directory'
import { tasks } from './tasks'
import NodeSearch from '../inventory/NodeSearch'
import type { Entry } from './core'

export const features: Entry[] = [
  ...directory,
  tasks,
  { id: 'node-types', label: '节点类型', icon: <DeploymentUnitOutlined />, permission: 'nodes.types', Page: lazy(() => import('../inventory/Definitions')) },
  { id: 'nodes', Search: NodeSearch, nodeTarget: ['nodes.read'], label: '节点清单', keywords: ['导入', '节点表格', '批量改名'], icon: <HddOutlined />, permission: ['nodes.read', 'nodes.create'], Page: lazy(() => import('../inventory/Nodes')) },
  { id: 'node-groups', label: '节点分组', icon: <ApartmentOutlined />, permission: ['nodes.groups', 'nodes.approve'], Page: lazy(() => import('../inventory/Groups')) },
]
