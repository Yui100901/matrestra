import { createContext } from 'react'
import type { BuildProfile, DeployTarget, GraphPort, GraphSummary, GraphValue, ProjectUse, StepAttempt } from '../../api/generated'

export type ChainScope = {
  id: string
  name: string
  graphs: GraphSummary[]
  current: string
  refreshGraphs: () => void
  profiles: BuildProfile[]
  targets: DeployTarget[]
  canReadArtifacts: boolean
  canBuild: boolean
  canDeploy: boolean
  canExecute: boolean
  loading: boolean
  refresh: () => void
  machineName: (machine: ProjectUse) => string
  renderProfile?: (profile: BuildProfile | undefined, change: (value: string) => void) => React.ReactNode
  renderAttempt: (attempt: StepAttempt, run: string, build: boolean) => React.ReactNode
  renderSelection: (kind: string, value: string) => React.ReactNode
  renderVariables: (ports: GraphPort[], action: { bind: (ports: GraphPort[]) => void } |
    { inputs: GraphValue[]; fill: (inputs: GraphValue[]) => void; disabled: boolean }) => React.ReactNode
  renderResource: (port: GraphPort, value: string | undefined, change: (v?: string) => void, busy: boolean) => React.ReactNode
}
export const ProjectScope = createContext<ChainScope | undefined>(undefined)
export const pin = (v: { id: string; revision: number }) => v.id + '@' + v.revision

export function targetLabel(v: DeployTarget, project: ChainScope) {
  return [v.name, v.stage === 'production' ? '生产' : '测试', project.machineName(v.machine), v.path].join(' · ')
}
