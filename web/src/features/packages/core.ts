import type { ComponentType, ReactNode } from 'react'
import type { Context } from '../account/Workspace'
import type { GraphPort } from '../../api/generated'

export type SettingControl = {
  context: Context
  port: GraphPort
  change: (value: GraphPort) => void
}

export type Entry = {
  standalone?: boolean
  nodeTarget?: string[]
  id: string
  label: string
  keywords?: string[]
  icon: ReactNode
  permission: string | string[]
  Page: ComponentType<Context>
  Overview?: ComponentType<Context>
  SettingBinding?: ComponentType<SettingControl>
}
export const features: Entry[] = []
