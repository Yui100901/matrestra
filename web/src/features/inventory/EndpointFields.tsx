import { Alert, Input, InputNumber, Select } from 'antd'
import type { NodeEndpoint, NodeSchema } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { Series } from '../../patterns/Series'
import { capabilities } from './labels'
import s from '../../patterns/Fields.module.css'

export default function EndpointFields({ endpoints, schema, change, ssh }: {
  endpoints: NodeEndpoint[]; schema?: NodeSchema; ssh?: boolean; change: (values: NodeEndpoint[]) => void
}) {
  const endpoint = (): NodeEndpoint => ({
    id: '', label: '', transport: ssh ? 'ssh' : 'https', host: '', port: ssh ? 22 : 443, capabilities: [],
  })
  return <Series label="端点" items={endpoints} template={endpoint} limit={32} change={change}>
    {(e, set, n) => <>
      {e.id && <CopyableID value={e.id} label="复制端点标识" />}
      <div className={s.fields}>
        <label className={s.field}>端点名称<Input aria-label={'端点' + n + '名称'} maxLength={80} value={e.label} onChange={ev => set({ ...e, label: ev.target.value })} /></label>
        <label className={s.field}>协议<Select aria-label={'端点' + n + '协议'} value={e.transport}
          options={['https', 'mqtts', 'wss', 'ssh', 'tcp'].map(value => ({ value, label: value.toUpperCase() }))}
          onChange={transport => set({ ...e, transport })} /></label>
        <label className={s.field}>主机<Input aria-label={'端点' + n + '主机'} value={e.host} placeholder="域名或 IP 地址" maxLength={253}
          onChange={ev => set({ ...e, host: ev.target.value })} /></label>
        <label className={s.field}>端口<InputNumber aria-label={'端点' + n + '端口'} min={1} max={65535} precision={0} value={e.port} onChange={port => set({ ...e, port: port ?? 0 })} /></label>
      </div>
      <label className={s.field}>绑定能力<Select mode="multiple" showSearch={{ optionFilterProp: 'label' }} aria-label={'端点' + n + '绑定能力'} options={capabilities(schema)} value={e.capabilities}
        onChange={values => set({ ...e, capabilities: values })} /></label>
      {e.capabilities.some(v => !capabilities(schema).some(option => option.value === v)) &&
        <Alert type="warning" title="有能力在目标版本中已移除，请解除相应绑定" showIcon />}
    </>}
  </Series>
}
