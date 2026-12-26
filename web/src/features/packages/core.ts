import type { ComponentType, ReactNode } from 'react'
import type { Context } from '../account/Workspace'
import type { Client } from '../../api/client'
import type { Account, GraphPort } from '../../api/generated'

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
  accountLabel?: string
  icon: ReactNode
  permission: string | string[]
  available?: (account: Account) => boolean
  Page: ComponentType<Context>
  Search?: ComponentType<{ client: Client; term: string; go: (href: string) => void }>
  Overview?: ComponentType<Context>
  showOverview?: (account: Account) => boolean
  SettingPins?: ComponentType<SettingPinsProps>
  SettingBinding?: ComponentType<SettingControl>
  ProjectSummary?: ComponentType<{ client: Client; projectId: string }>
}
export const features: Entry[] = []
