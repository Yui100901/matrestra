import { createContext } from 'react'
import type { ResourceSelection } from './projectPlan'
import type { BuildProfile, ContainerHost, DeployTarget, GraphDraft, GraphNode, GraphPort, GraphSummary, GraphValue, ProjectUse, RuleSpec, StepAttempt, StepSpec } from '../../api/generated'

export type ChainScope = {
  id: string
  name: string
  graphs: GraphSummary[]
  catalog: StepSpec[]
  current: string
  refreshGraphs: () => void
  profiles: BuildProfile[]
  docker: ContainerHost[]
  stackTargets?: ContainerHost[]
  dockerLoading: boolean
  targets: DeployTarget[]
  canReadArtifacts: boolean
  canBuild: boolean
  canDeploy: boolean
  canExecute: boolean
  loading: boolean
  refresh: () => void
  renderHook: (rule: RuleSpec, entry?: GraphNode, patch?: (value: Partial<RuleSpec>) => void) => React.ReactNode
  machineName: (machine: ProjectUse) => string
  addRepository?: (select: (lock: string) => void, later?: () => void) => void
  addService?: (select: (target: DeployTarget) => void) => void
  renderProfile?: (profile: BuildProfile | undefined, change: (value: string) => void) => React.ReactNode
  renderFlowTemplate?: (draft: GraphDraft, edit: (next: GraphDraft, id: string) => void,
    examples: () => void, close: () => void) => React.ReactNode
  renderDockerPreset?: (draft: GraphDraft, selected: GraphNode | undefined, busy: boolean,
    edit: (next: GraphDraft, id: string) => void, close: () => void) => React.ReactNode
  renderAttempt: (attempt: StepAttempt, run: string, build: boolean) => React.ReactNode
  verifySelections: (items: ResourceSelection[]) => Promise<{ blocked: boolean; rows: React.ReactNode }>
  renderVariables: (ports: GraphPort[], action: { bind: (ports: GraphPort[]) => void } |
    { inputs: GraphValue[]; fill: (inputs: GraphValue[]) => void; disabled: boolean }) => React.ReactNode
  renderResource: (port: GraphPort, value: string | undefined, change: (v?: string) => void, busy: boolean, executable?: boolean, onlyRepository?: (id: string) => void, directory?: boolean) => React.ReactNode
}
export const ProjectScope = createContext<ChainScope | undefined>(undefined)
export const pin = (v: { id: string; revision: number }) => v.id + '@' + v.revision

export function targetLabel(v: DeployTarget, project: ChainScope) {
  return [v.name, v.stage === 'production' ? '生产' : '测试', project.machineName(v.machine), v.path].join(' · ')
}
