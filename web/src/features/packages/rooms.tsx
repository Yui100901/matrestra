import { features as iot } from './iot'
import { engine } from './engine'
import type { Entry } from './core'

export const features: Entry[] = [...iot, ...engine]
