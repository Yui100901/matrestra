import { useState } from 'react'
import { Button, Select } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import type { Client } from '../../api/client'
import { validUnit } from './sources'
import s from '../../patterns/Fields.module.css'

// Opening a registration form must never connect to a host.
export default function UnitPicker({ client, node, selector, choose }: {
  client: Client; node: string; selector: string; choose: (unit: string) => void
}) {
  const [read, request] = useState(false)
  const q = useQuery(client, 'sshServiceList', { id: node }, read)
  const units = q.data?.items.filter(v => validUnit.test(v.unit))
  return <div className={s.field}>
    <Button loading={read && !q.data && !q.error} onClick={() => read ? q.reload() : request(true)}>通过 SSH 查询服务</Button>
    {q.error && <span role="alert" className={s.problem}>{q.error}</span>}
    {units && (units.length ? <Select aria-label="选择系统服务" placeholder="查询 systemd 服务名称"
      showSearch={{ optionFilterProp: 'label' }} value={units.find(v => v.unit === selector)?.unit}
      options={units.map(v => ({ label: v.unit + ' · ' + v.sub, value: v.unit }))} onChange={choose} /> :
      <span className={s.muted}>当前没有可选的服务单元，可直接填写完整的 .service 名称。</span>)}
  </div>
}
