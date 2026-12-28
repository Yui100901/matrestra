import { useState } from 'react'
import { Alert, Button, Input, Modal, Tabs, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerInventory, ContainerImage, ContainerVolume } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { Code, ContainerLogLink, kind, stamp, status, target } from './Common'
import { sharedImageLayers } from './imageEvidence'
import { heldBy } from './assetReferences'
import EngineAdvice from './EngineAdvice'
import s from '../../patterns/Fields.module.css'

type Scope = {client:Client;host:ContainerHost;open:(id:string)=>void}
const size = (n?:number) => n === undefined || n < 0 ? '未提供' : n >= 1024 ** 3
  ? (n / 1024 ** 3).toFixed(2)+' GiB' : (n / 1024 ** 2).toFixed(1)+' MiB'

export function Retention({client,host,open,item,remove}:Scope & {
  item:ContainerImage|ContainerVolume; remove?:boolean
}) {
  const {busy,error,run} = useAction()
  const image = 'id' in item
  const action = (item.protected?'unprotect_':'protect_') + (image?'image':'volume')
  function preview(op:string) {
    void run(async () => {
      const result=await client.call('containerPreview', {target:target(host),kind:op,reason:'控制台 · '+kind[op],
        containerId:'',packageId:'',name:image?'':item.name,image:image?item.id:''})
      open(result.id)
    })
  }
  return <>
    <Button disabled={busy} onClick={() => preview(action)}>{item.protected?'解除保护':'保留保护'}</Button>
    {!image && remove && <Button danger disabled={busy || !!item.protected || !!heldBy(item)} onClick={() => preview('remove_volume')}>删除空闲卷</Button>}
    {error && <Alert type="error" title={error} description="请刷新清单。有关联容器、管理标签或恢复记录的卷不会被删除。" />}
  </>
}

function Report({client,host,open,data,images,control}:Scope & {data:ContainerInventory;images:boolean;control:boolean}) {
  const [filter, search] = useState('')
  const report = data.report
  if (!report || host.engine !== data.host.engine || host.policyRevision !== data.host.policyRevision)
    return <Alert type="warning" title="引擎或授权范围已变化，请刷新主机清单。" />
  const needle = filter.trim().toLowerCase()
  const matches=(...keys:string[])=>keys.some(k=>k.toLowerCase().includes(needle))
  const sharedLayers=sharedImageLayers(data.images)
  const failures=data.containers.filter(c=>c.health==='unhealthy'||c.state==='restarting'||c.state==='dead'||c.exitCode!==0)
  const missing:Record<string,string>={usage:'磁盘占用',version:'引擎版本',networks:'网络'}
  return <div className={s.stack}>
    <div className={s.muted}>{host.name} · Docker {report.version || '版本未知'} · {stamp(report.observedAt)}</div>
    <EngineAdvice client={client} data={data} />
    {!!report.unavailable.length && <Alert type="warning" title={'以下数据未取得 · '+report.unavailable.map(e=>missing[e] ?? e).join('、')} />}
    <div className={s.actions}>
      <Tag color={failures.length?'warning':'success'}>异常容器 {failures.length}</Tag>
      <span>运行中 {data.containers.filter(c=>c.state==='running').length} / {data.containers.length}</span>
      <span>共享镜像层 {sharedLayers.length}</span>
    </div>
    <Input allowClear value={filter} onChange={e=>search(e.target.value)} placeholder="筛选名称、镜像、挂载点或服务" />
    <Tabs items={[
      {key:'mounts',label:'挂载归属',children:data.containers.map(c=>{
        const title=[c.config?.project,c.config?.service].filter(Boolean).join(' / ')
        if (!matches(c.name,title,c.image,...c.mounts.flatMap(m=>[m.name,m.destination])))return null
        return <div key={c.id} className={s.row}><div className={s.grow}>
          <strong>{c.name}</strong> · {status[c.state] ?? c.state} · 重启 {c.restartCount} 次
          {title && <div>Compose 项目与服务 · {title}</div>}
          {failures.includes(c) && <Tag color="warning">{c.health || '退出码 '+c.exitCode}</Tag>}
          {c.mounts.map(m=><div className={s.code} key={m.destination}>{m.name || m.type} → {m.destination} · {m.access}</div>)}
          {!c.mounts.length && <div className={s.muted}>无挂载</div>}
        </div><ContainerLogLink host={host} name={c.name} /></div>
      })},
      {key:'volumes',label:'卷 '+data.volumes.length,children:data.volumes.map(v=>{
        const uses=data.containers.flatMap(c=>c.mounts.filter(m=>m.type==='volume'&&m.name===v.name).map(m=>c.name+' → '+m.destination+' · '+m.access))
        const usage=report.volumes.find(x=>x.id===v.name)
        if (!matches(v.name,...uses))return null
        const free = !uses.length && !heldBy(v) && usage?.references===0 && v.local && !v.managed && !v.name.startsWith('matrestra-')
        return <div key={v.name} className={s.row}>
          <div className={s.grow}><strong className={s.wrap}>{v.name}</strong> · {v.driver} · {size(usage?.bytes)}
            {v.protected && <Tag>受保护</Tag>}
            {heldBy(v) && <Tag color="warning">{heldBy(v)}</Tag>}
            {uses.map(u=><div className={s.code} key={u}>{u}</div>)}
            {!uses.length && !heldBy(v) && <div className={s.muted}>{free?'当前未引用，删除前会重新核对。':'占用信息不足或系统管理的卷，仅供查看。'}</div>}
          </div>
          {images && <Retention client={client} host={host} item={v} open={open} remove={control&&free}/>}
        </div>
      })},
      {key:'images',label:'镜像 '+data.images.length,children:<>
        {data.images.map(img=>{
          const usage=report.images.find(x=>x.id===img.id)
          const users=data.containers.filter(c=>c.image===img.id).map(c=>c.name)
          if (!matches(img.id,...img.tags,...users))return null
          return <div className={s.row} key={img.id}>
            <div className={s.grow}><strong className={s.wrap}>{img.tags[0] || img.id.slice(7,19)}</strong>
              {img.protected && <Tag>受保护</Tag>}
              {heldBy(img) && <Tag color="warning">{heldBy(img)}</Tag>}
              <div>镜像大小 {size(usage?.bytes ?? img.size)} · 共享 {size(usage?.shared)}</div>
              <div>引用容器 · {users.join('、') || '无'}</div>
            </div>
            {images && <Retention client={client} host={host} open={open} item={img}/>}
          </div>
        })}
        <details><summary>共享层明细 · {sharedLayers.length}</summary>
          {sharedLayers.map(([id,owners])=><Code label={owners.join('、')} key={id} value={id}/>)}
        </details>
      </>},
      {key:'networks',label:'网络 '+report.networks.length,children:report.networks.filter(n=>matches(n.name,n.driver,...n.subnets)).map(n=>
        <div className={s.row} key={n.name}><div className={s.grow}>
          <strong>{n.name}</strong> · {n.driver}
          <div className={s.code}>{n.subnets.join(' · ')}</div>
          <div>关联容器 · {data.containers.filter(c=>c.config?.networks.includes(n.name)).map(c=>c.name).join('、') || '无'}</div>
        </div></div>)},
    ]}/>
  </div>
}

export default function Resources(props:Scope & {images:boolean;control:boolean}) {
  const [visible,show]=useState(false)
  const report=useQuery(props.client,'containerReport',target(props.host),visible)
  return <>
    <Button onClick={()=>show(true)}>资源诊断</Button>
    <Modal title="Docker 资源诊断" width={860} open={visible} onCancel={()=>show(false)}
      footer={<Button onClick={report.reload}>刷新诊断</Button>}>
      {report.error ? <Alert type="error" title={report.error}/> :
       report.data ? <Report {...props} data={report.data} open={id=>{show(false);props.open(id)}}/> : <LoadState state="loading"/>}
    </Modal>
  </>
}
