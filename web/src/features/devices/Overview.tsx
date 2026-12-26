import { connected } from '../../patterns/deviceSession'
import { PageLink } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import Metric from '../account/Metric'
import type { Context } from '../account/Workspace'

export default function Overview({ client }: Context) {
  const { data, error, reload } = useRead(client, 'deviceList')
  const now = Date.now()
  return <Metric title="在线设备" refresh="刷新在线设备" reload={reload} error={error}
    value={data?.filter(v => connected(v, now)).length} unit="台" hint={'最近读取 · 可见设备 ' + (data?.length ?? 0) + ' 台'}>
    <PageLink to="devices" label="查看设备接入" />
  </Metric>
}
