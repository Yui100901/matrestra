import type { ComponentType, ReactNode } from 'react'
import type { Context } from '../account/Workspace'
import type { Client } from '../../api/client'
import type { GraphPort } from '../../api/generated'

export type SettingControl = {
  context: Context
  port: GraphPort
  change: (value: GraphPort) => void
}

export type SettingPinsProps = { client: Client; pins: { entry: string; port: GraphPort }[] }

export type Entry = {
  // Additional required capabilities, including for a direct URL.
  requires?: string[]
  standalone?: boolean
  searchOnly?: boolean
  nodeTarget?: string[]
  id: string
  label: string
  keywords?: string[]
  icon: ReactNode
  permission: string | string[]
  Page: ComponentType<Context>
  Overview?: ComponentType<Context>
  SettingPins?: ComponentType<SettingPinsProps>
  SettingBinding?: ComponentType<SettingControl>
  ProjectSummary?: ComponentType<{ client: Client; projectId: string }>
}
export const features: Entry[] = []
