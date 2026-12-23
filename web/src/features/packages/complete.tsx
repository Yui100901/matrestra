import { features as commercial } from './license'
import { vault } from './resources'
import type { Entry } from './core'

export const features: Entry[] = [...commercial, ...vault]
