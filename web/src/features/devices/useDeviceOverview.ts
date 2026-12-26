import type { DeviceOverviewQuery } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'

// One source can disappear while others keep the page accessible. Invalidate
// both the dashboard count and the list, without fetching per device or on
// every session heartbeat. The server still intersects each object's grants.
const sources = ['identity.read', 'telemetry.read', 'telemetry.events', 'notices.read',
  'events.read', 'events.subscribe', 'nodes.read', 'nodes.groups', 'nodes.approve', 'nodes.manage', 'actions.read', 'actions.run']

export function useDeviceOverview({ client, account }: Context, query: DeviceOverviewQuery) {
  const scope = sources.filter(point => has(account, point)).join(',')
  return useQuery(client, 'deviceOverview', query, true, scope)
}
