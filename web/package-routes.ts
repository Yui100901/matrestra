import { endpoints } from './src/api/generated.ts'
import core from './assemblies/core.json' with { type: 'json' }
import directory from './assemblies/directory.json' with { type: 'json' }
import inventory from './assemblies/inventory.json' with { type: 'json' }
import rooms from './assemblies/rooms.json' with { type: 'json' }
import flows from './assemblies/flows.json' with { type: 'json' }
import iot from './assemblies/iot.json' with { type: 'json' }
import mqtt from './assemblies/mqtt.json' with { type: 'json' }
import wss from './assemblies/wss.json' with { type: 'json' }
import sensors from './assemblies/sensors.json' with { type: 'json' }
import resources from './assemblies/resources.json' with { type: 'json' }
import license from './assemblies/license.json' with { type: 'json' }
import projects from './assemblies/projects.json' with { type: 'json' }
import ssh from './assemblies/ssh.json' with { type: 'json' }
import services from './assemblies/services.json' with { type: 'json' }
import engine from './assemblies/engine.json' with { type: 'json' }
import logs from './assemblies/logs.json' with { type: 'json' }
import ops from './assemblies/ops.json' with { type: 'json' }
import containers from './assemblies/containers.json' with { type: 'json' }
import delivery from './assemblies/delivery.json' with { type: 'json' }
import notifications from './assemblies/notifications.json' with { type: 'json' }
import ai from './assemblies/ai.json' with { type: 'json' }
import complete from './assemblies/complete.json' with { type: 'json' }
import full from './assemblies/full.json' with { type: 'json' }

export const packages = new Map<string, ReadonlyArray<{ id: string }>>([
  ['rooms', rooms], ['flows', flows], ['iot', iot], ['mqtt', mqtt], ['wss', wss], ['sensors', sensors], ['directory', directory], ['inventory', inventory], ['resources', resources],
  ['license', license], ['projects', projects], ['ssh', ssh], ['services', services], ['engine', engine], ['logs', logs], ['ops', ops], ['delivery', delivery], ['containers', containers], ['notifications', notifications], ['ai', ai], ['complete', complete],
])

// This table runs at build time. Require each new API family to declare
// its owner before including any of its paths in a deployed browser bundle.
const owners = new Map<string, string>([
  ['notifications', 'notifications'], ['ai', 'ai'],
  ['containers', 'containers'],
  ['projects', 'projects'], ['ssh', 'ssh'], ['services', 'services'], ['logs', 'logs'], ['ops', 'ops'], ['delivery', 'delivery'], ['engine', 'engine'], ['catalog', 'catalog'], ['nodes', 'nodes'], ['devices', 'identity'], ['mqtt', 'mqtt'], ['telemetry', 'telemetry'], ['events', 'events'], ['notices', 'notices'], ['actions', 'actions'], ['batches', 'batches'], ['scenes', 'scenes'], ['clients', 'clients'], ['vault', 'vault'],
  ['products', 'products'], ['licenses', 'licenses'], ['objects', 'notes'],
  ['iam', 'iam'], ['login', 'iam'], ['logout', 'iam'], ['me', 'iam'],
  ['setup', 'iam'], ['spaces', 'iam'], ['modules', 'platform'], ['resources', 'platform'], ['instance', 'platform'],
])

export function routesFor(mode: string) {
  const manifest = mode === 'lab-full' ? full : packages.get(mode) ?? core
  const installed = new Set(manifest.map(m => m.id))
  return Object.fromEntries(Object.entries(endpoints).filter(([, e]) => {
    if (e.path === '/readyz' || e.path === '/healthz') return true
    const family = e.path.split('/')[3]
    if (family === 'device-tls') return installed.has('https') || installed.has('wss')
    const owner = family && owners.get(family)
    if (!owner) throw new Error('Missing module for endpoint ' + e.path)
    return installed.has(owner)
  }))
}
