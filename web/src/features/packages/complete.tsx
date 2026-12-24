import { features as commercial } from './license'
import { vault } from './resources'
import { projects } from './projects'
import type { Entry } from './core'

export const features: Entry[] = [...commercial, ...projects, ...vault]
