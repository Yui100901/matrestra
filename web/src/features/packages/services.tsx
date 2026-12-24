import { lazy } from 'react'
import { RadarChartOutlined } from '@ant-design/icons'
import type { Entry } from './core'
import { calendar } from './calendar'
import { features as base } from './directory'

export const services: Entry[] = [
  { id: 'services', label: '服务监控', icon: <RadarChartOutlined />, permission: ['services.read','services.create'], Page: lazy(() => import('../services/Services')) },
]
export const features: Entry[] = [...base, ...services, calendar]
