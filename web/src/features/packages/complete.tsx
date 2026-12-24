import { assistant } from './ai'
import { features as commercial } from './license'
import { vault } from './resources'
import { projects } from './projects'
import { withSSH } from './ssh'
import { services } from './services'
import { engine } from './engine'
import { logs } from './logs'
import { ops } from './ops'
import { delivery } from './delivery'
import type { Entry } from './core'

export const features: Entry[] = withSSH([...commercial, ...assistant, ...delivery, ...ops, ...logs, ...engine, ...services, ...projects, ...vault])
