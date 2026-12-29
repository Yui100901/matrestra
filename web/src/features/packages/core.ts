import type { ComponentType, ReactNode } from 'react'
import type { Context } from '../account/Workspace'
import type { Client } from '../../api/client'
import type { Account, GraphPort, NodeDetail, NodeEndpoint, NodeGroup, Project, ProjectDetail, Server, ServerProjectQuery, SSHDetail } from '../../api/generated'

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
  nodeTarget?: string[]
  id: string
  label: string
  keywords?: string[]
  accountLabel?: string
  stopImpact?: { module: string; labels: Record<string, string>; note: string }
  icon: ReactNode
  permission: string | string[]
  available?: (account: Account) => boolean
  MqttSettings?: ComponentType<Context>
  DeviceTLSSettings?: ComponentType<Context>
  GatewaySettings?: ComponentType<Context>
  ServiceRuntime?: ComponentType<Context>
  Page: ComponentType<Context>
  Search?: ComponentType<{ client: Client; term: string; go: (href: string) => void }>
  Overview?: ComponentType<Context>
  showOverview?: (account: Account) => boolean
  SettingPins?: ComponentType<SettingPinsProps>
  SettingBinding?: ComponentType<SettingControl>
  ServerMonitoring?: ComponentType<{ client: Client; servers: Server[]; groups?: NodeGroup[]; initial: string[]; ops?: boolean; delivery?: boolean; docker?: boolean }>
  serverTerminal?: {
    label: string
    keywords: string[]
    available: (account: Account) => boolean
    Page: ComponentType<Context & { servers: Server[]; close: () => void }>
  }
  ServerConfigFiles?: ComponentType<{ client: Client; server: Server }>
  ServerProjects?: ComponentType<{ client: Client; source: ServerProjectQuery; name: string; close: () => void }>
  ServerPanel?: ComponentType<{ client: Client; server: string }>
  ModuleSettings?: ComponentType<{ client: Client }>
  ServerAccess?: ComponentType<Context & {
    node: NodeDetail; checking: boolean; section: string; changed: () => void; preferred?: string
    editEndpoint?: (value: NodeEndpoint) => void
  }>
  HostCommands?: ComponentType<{ client: Client; node: NodeDetail; detail: SSHDetail; disabled: boolean }>
  ServicePortal?: ComponentType<Context>
  ProjectPanel?: ComponentType<Context & { project: Project; embedded: boolean }>
  ExecutionSettings?: ComponentType<{ client: Client; projectId?: string }>
  ProjectSummary?: ComponentType<{ client: Client; projectId: string; environment?: string }>
  InitialResources?: ComponentType<{ client: Client; detail: ProjectDetail; section: 'repos' | 'products' | 'services' }>
}
export const features: Entry[] = []
