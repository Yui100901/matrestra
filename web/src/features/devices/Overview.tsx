import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import Metric from '../account/Metric'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'

export default function Overview({ client, account }: Context) {
  const { data, error, reload } = useQuery(client, 'deviceOverview', { summaryOnly: true, filter: '', keyword: '', offset: 0 })
  const access = has(account, 'identity.read')
  const title = access ? '在线设备' : '设备总览'
  const count = data && (access ? data.access?.online ?? 0 : data.devices)
  const hint = [data?.access && '待接入 ' + data.access.pending + ' 台', data?.readings && '读数过期 ' + data.readings.stale + ' 台',
    data?.inbox && '未读 ' + data.inbox.records + ' 条'].filter(Boolean).join(' · ')
  return <Metric title={title} refresh={'刷新' + title} reload={reload} error={error} value={count} unit="台"
    hint={hint || '当前授权范围内的设备'}>
    <PageLink to="device-overview" label="查看设备总览" />
    <PageLink to="devices" label="查看设备接入" />
  </Metric>
}
