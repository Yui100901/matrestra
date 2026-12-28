import { useState } from 'react'
import { Alert, Button, Modal, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget, RuntimeLocation } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { UnitControl, UnitStatus } from '../ssh/UnitControl'
import { Code, kind as actions, sameHost, status, target } from '../containers/Common'
import ContainerControls from '../containers/ContainerControls'
import RecordView from '../containers/Record'
import s from '../../patterns/Fields.module.css'

type Props = { client:Client; target:DeployTarget; location:RuntimeLocation }

function Unit({client,target:t,location}:Props) {
  const node = t.machine.target
  const { data, error, reload } = useQuery(client,'sshServiceList',{id:node})
  const [result, report] = useState('')
  const exact = data?.items.filter(v=>v.unit===location.name)
  const item = exact?.length===1 ? exact[0] : undefined
  return <>
    {result && <Alert type="success" title={result}/>}
    {error && <Alert type="error" title="无法读取系统服务" description={error+'。请核对 SSH 接入和采集权限。'}/>}
    {data && !item && <Alert type="warning" title="指定系统服务不存在或未加载，请核对服务器和单元名。"/>}
    {item && <div className={s.actions}><UnitStatus item={item}/><span>{item.description}</span></div>}
    <div className={s.actions}>
      <Button loading={!data && !error} onClick={reload}>刷新状态</Button>
      <PageLink to="servers" params={{server:node,tab:'systemd',unit:location.name}} label="定位系统服务" newTab/>
      {data?.canControl && item && <UnitControl client={client} node={node} name={t.name} item={item} location={location}
        done={message=>{report(message);reload()}}/>}
    </div>
  </>
}

function Container({client,target:t,location}:Props) {
  const [record, open] = useState('')
  const [quick, confirm] = useState(false)
  const {busy,error,run,clear} = useAction()
  const page = useQuery(client,'containerList',{projectId:t.projectId,id:record,offset:0})
  const host = page.data?.targets.find(v=>v.targetId===t.id && v.projectId===t.projectId &&
    v.revision===t.revision && v.fingerprint===t.fingerprint && v.stage===t.stage)
  const inventory = useQuery(client,'containerInventory',{projectId:t.projectId,targetId:t.id,revision:t.revision},!!host && !record)
  const snapshot = inventory.data
  const exact = snapshot?.containers.filter(v=>v.name===location.name)
  const item = exact?.length===1 ? exact[0] : undefined
  function refresh() {clear();open('');page.reload();inventory.reload()}
  if (page.error || inventory.error) return <Alert type="error" title="无法读取容器" description={page.error || inventory.error}
    action={<Button onClick={refresh}>重试</Button>}/>
  if (!page.data) return <LoadState state="loading"/>
  if (record) {
    const operation = page.data.items.find(v=>v.id===record && v.projectId===t.projectId && v.host.targetId===t.id &&
      v.host.revision===t.revision && v.name===location.name)
    if (!operation) return <Alert type="warning" title="操作记录不可见，请到项目容器管理核对。"/>
    return <RecordView client={client} item={operation} hosts={page.data.targets} quick={quick} consumed={()=>confirm(false)}
      back={refresh} backLabel="返回服务状态" open={open} reload={page.reload}/>
  }
  if (!host || snapshot && !sameHost(snapshot.host,host))
    return <Alert type="warning" title="此实例的容器接入不可用或已变化，请刷新项目后核对。"/>
  if (!snapshot) return <LoadState state="loading"/>
  if (!item || !/^[a-f0-9]{64}$/.test(item.id))
    return <Alert type="warning" title="未找到唯一匹配的容器，请核对名称和部署状态。" action={<Button onClick={refresh}>刷新状态</Button>}/>
  return <>
    <div className={s.actions}>
      <Tag color={item.state==='running'?'green':undefined}>{status[item.state] || item.state}</Tag>
      {item.health && <Tag>{status[item.health] || item.health}</Tag>}
      {item.autoRemove && <span>此容器退出时会自动删除，已禁用启停。</span>}
    </div>
    <Code label="容器" value={item.id}/>
    <Code label="镜像" value={item.image}/>
    {error && <Alert type="error" title={error} description="请刷新状态并核对容器、日志绑定和当前权限。"/>}
    <div className={s.actions}>
      <Button disabled={busy} onClick={refresh}>刷新状态</Button>
      <PageLink to="containers" params={{project:t.projectId,target:t.id,container:item.id}} label="定位容器" newTab/>
      {page.data.canControl && !host.disabledControl && !snapshot.host.disabledControl && <ContainerControls item={item} busy={busy}
        prepare={(v,action)=>void run(async()=>{
          const plan = await client.call('containerPreview',{target:target(host),kind:action,location,
            name:'',packageId:'',containerId:v.id,reason:'项目服务 · '+actions[action]})
          if (!sameHost(plan.host,host) || plan.name!==location.name || plan.containerId!==v.id || plan.kind!==action)
            throw new Error('容器已变化，请重新读取。')
          confirm(true)
          open(plan.id)
        })}/>}
    </div>
  </>
}

export default function ServiceRuntime({kind,close,...props}:Props & {kind:string;close:()=>void}) {
  const {target:t,location} = props
  return <Modal open width={780} footer={null} onCancel={close} title={'服务状态 · '+location.name}>
    <div className={s.stack}>
      <div className={s.actions}>
        <Tag color={t.stage==='production'?'orange':'green'}>{t.stage==='production'?'生产':'测试'}</Tag>
        <strong className={s.grow}>{t.name} · {kind==='journal'?'systemd':'Docker'}</strong>
        <PageLink to="logs" params={{source:location.sourceId,open:'1'}} label="查看日志" newTab/>
      </div>
      <span className={s.code}>服务器 {t.machine.target} · {t.fingerprint}</span>
      {kind==='journal' ? <Unit {...props}/> : <Container {...props}/>}
    </div>
  </Modal>
}
