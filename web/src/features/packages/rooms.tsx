import { devices as iot } from './iot'
import { engine } from './engine-projects'
import type { Entry } from './core'

export const features: Entry[] = [...iot, ...engine]
