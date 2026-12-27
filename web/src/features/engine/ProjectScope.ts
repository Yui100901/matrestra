import { createContext } from 'react'
import type { BuildProfile, DeployTarget, GraphPort } from '../../api/generated'

export type ChainScope = {
  id: string
  profiles: BuildProfile[]
  targets: DeployTarget[]
  canReadArtifacts: boolean
  refresh: () => void
  renderResource: (port: GraphPort, value: string | undefined, change: (v?: string) => void, busy: boolean) => React.ReactNode
}
export const ProjectScope = createContext<ChainScope | undefined>(undefined)
export const pin = (v: { id: string; revision: number }) => v.id + '@' + v.revision
