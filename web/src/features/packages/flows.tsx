import { features as projects } from './projects'
import { engine } from './engine'
import type { Entry } from './core'

export const features: Entry[] = [...projects, ...engine]
