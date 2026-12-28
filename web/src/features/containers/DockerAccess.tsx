import { useState } from 'react'
import { Button, Modal, Select } from 'antd'
import type { Client } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import { PageLink } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'

export function DockerAccess({client, projectId}: {client:Client; projectId:string}) {
  const [open, show] = useState(false)
  const [server, select] = useState<string>()
  const nodes = useRead(client,'nodeList', open)
  const options = nodes.data?.filter(n => !n.retired && n.kind === 'server').map(n => ({value:n.id, label:n.name}))
  return <>
    <Button onClick={() => show(true)}>选择服务器</Button>
    <Modal open={open} title="在服务器上接入 Docker" footer={null} onCancel={() => show(false)}>
      <div className={s.stack}>
        <span>选择已登记的服务器，在 Docker 接入设置中关联当前项目。检测通过并保存后即可使用。</span>
        <Select aria-label="选择 Docker 服务器" placeholder="按服务器名称查找" value={server} options={options}
          loading={!nodes.data && !nodes.error} showSearch={{optionFilterProp:'label'}} onChange={select} />
        <div className={s.actions}>
          {server && options?.some(o => o.value === server) &&
            <PageLink to="servers" params={{server,tab:'containers',project:projectId}} label="前往 Docker 接入" />}
          <PageLink to="servers" label="服务器管理" />
        </div>
      </div>
    </Modal>
  </>
}
