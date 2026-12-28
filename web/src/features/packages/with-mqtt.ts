import { lazy } from 'react'
import type { Entry } from './core'

const MqttSettings = lazy(() => import('../devices/MqttSettings'))
export const withMQTT = (entries: Entry[]): Entry[] =>
  entries.map(entry => entry.id === 'devices' ? { ...entry, MqttSettings } : entry)
