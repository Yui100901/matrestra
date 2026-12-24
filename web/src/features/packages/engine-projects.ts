import { lazy } from 'react'
import { engine as standalone } from './engine'
import type { Entry } from './core'

// Only mixed assemblies ship the selector for fixed project settings.
export const engine: Entry[] = standalone.map(entry => entry.id === 'engine'
  ? { ...entry, SettingBinding: lazy(() => import('../projects/SettingBinding')) }
  : entry)
