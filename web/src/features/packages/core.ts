import type { ComponentType, ReactNode } from 'react'
import type { Context } from '../account/Workspace'

export type Entry = {
  id: string
  label: string
  icon: ReactNode
  permission: string | string[]
  Page: ComponentType<Context>
}
export const features: Entry[] = []
