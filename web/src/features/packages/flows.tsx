import { features as projects } from './projects'
import { engine } from './engine-projects'
import { scenes } from './scenes'
import { tasks } from './tasks'
import type { Entry } from './core'

export const features: Entry[] = [...projects, ...scenes, tasks, ...engine]
