import { createContext } from 'react'

export const VariableScope = createContext<{
  settings: boolean
  environments: { id: string; name: string }[]
}>({ settings: false, environments: [] })
