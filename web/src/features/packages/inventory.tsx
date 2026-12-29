import { lazy } from 'react'
import { CloudServerOutlined, ApartmentOutlined, HddOutlined, DeploymentUnitOutlined } from '@ant-design/icons'
import { features as directory } from './directory'
import { tasks } from './tasks'
import NodeSearch from '../inventory/NodeSearch'
import type { Entry } from './core'

export const features: Entry[] = [
  ...directory,
  tasks,
  { id: 'servers', label: '服务器管理', icon: <CloudServerOutlined />, permission: ['nodes.read', 'nodes.create'],
    keywords: ['服务器分组', '群体控制', '模拟终端', '广播命令', '接入服务器', '资源占用'], Page: lazy(() => import('../servers/Servers')) },
  { id: 'node-types', label: '节点类型', icon: <DeploymentUnitOutlined />, permission: 'nodes.types', Page: lazy(() => import('../inventory/Definitions')) },
  { id: 'nodes', Search: NodeSearch, nodeTarget: ['nodes.read'], label: '节点清单', keywords: ['导入', '节点表格', '批量改名'], icon: <HddOutlined />, permission: ['nodes.read', 'nodes.create'], Page: lazy(() => import('../inventory/Nodes')) },
  { id: 'node-groups', label: '节点分组', icon: <ApartmentOutlined />, permission: ['nodes.groups', 'nodes.approve'], Page: lazy(() => import('../inventory/Groups')) },
]
