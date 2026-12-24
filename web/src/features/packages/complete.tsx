import { features as commercial } from './license'
import { vault } from './resources'
import { projects } from './projects'
import { withSSH } from './ssh'
import type { Entry } from './core'

export const features: Entry[] = withSSH([...commercial, ...projects, ...vault])
