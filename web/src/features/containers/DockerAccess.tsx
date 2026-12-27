import { useState } from 'react'
import { Alert, Button, Modal, Select } from 'antd'
import { ApiOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { DockerBinding } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { PageLink } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'

export function DockerAccess({client,projectId,changed,compact}: {client:Client;projectId:string;changed:()=>void;compact?:boolean}) {
  const { data } = useRead(client,'capabilities')
  const [open, show] = useState(false)
  const [target, choose] = useState('')
  const [proposal, confirm] = useState<DockerBinding>()
  const { busy, run, clear, error } = useAction()
  const can = (name: string) => data?.objects.some(v => v.module === name.split('.')[0] && v.id === projectId && v.actions.includes(name))
  const targets = useQuery(client, 'deployTargets', {id:projectId}, open)
  if (!can('containers.bind') || !can('delivery.targets')) return null
  const list = targets.data?.targets ?? []
  const item = list.find(v => v.id === target) ?? (list.length === 1 ? list[0] : undefined)
  function close() { show(false); choose(''); confirm(undefined); clear() }
  return <div className={s.actions}>
    <Button icon={<ApiOutlined />} onClick={() => show(true)}>接入 Docker 主机</Button>
    {!compact && <span className={s.muted}>从项目已有的部署目标选择服务器，核对 Docker 引擎。</span>}
    {open && <Modal open title="接入 Docker 主机" footer={null} onCancel={() => !busy && close()}>
      <div className={s.stack}>
        <Select aria-label="Docker 部署目标" placeholder="选择部署目标" loading={!targets.data && !targets.error}
          disabled={busy || !!proposal} value={item?.id} options={list.map(v => ({value:v.id,label:v.name+' · '+v.path}))}
          onChange={v=>{choose(v);clear()}} />
        {targets.error && <Alert type="error" title={targets.error} />}
        {targets.data && !list.length && <><span>请先为项目服务绑定已核验 SSH 的部署服务器。</span>
          <PageLink to="projects" params={{project:projectId,tab:'delivery',panel:'services'}} label="管理项目服务" /></>}
        {item && <div className={s.note}>
          <div>{item.stage === 'production' ? '生产' : '测试'} · {item.name}</div>
          <div className={s.code}>{item.fingerprint}</div>
          通过该目标的 SSH 连接读取 /var/run/docker.sock。需允许套接字转发，且该用户有 Docker 访问权限。
        </div>}
        {proposal && <Alert type="warning" title="确认将此引擎交由当前项目管理"
          description={<div className={s.wrap}>{proposal.endpoint.platform} · {proposal.endpoint.engine}。此项目的获授权成员将可访问该引擎的容器。每个引擎只可关联一个项目。</div>} />}
        {error && <Alert type="error" title={error} description="请检查 SSH 权限、Docker 服务、引擎是否已接入，以及部署目标是否已变更。" />}
        <div className={s.actions}>
          {proposal ? <Button type="primary" loading={busy} onClick={()=>void run(async()=>{
            await client.call('dockerBind',proposal); close(); changed()
          })}>确认接入</Button> : <Button type="primary" disabled={!item} loading={busy} onClick={()=>item && void run(async()=>{
            confirm(await client.call('dockerDetect',{projectId,targetId:item.id,revision:item.revision}))
          })}>检测引擎</Button>}
          <Button disabled={busy} onClick={close}>取消</Button>
        </div>
      </div>
    </Modal>}
  </div>
}
