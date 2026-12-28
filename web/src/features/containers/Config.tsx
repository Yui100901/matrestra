import { useState } from 'react'
import { Alert, Button, Modal, Select, Tabs } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerInventory, ContainerItem } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { Code, Hosts, target } from './Common'
import s from '../../patterns/Fields.module.css'

const yes = (v?:boolean) => v ? '是' : '否'
function fields(v:ContainerItem):Record<string,string> {
  const c=v.config
  return {
    '镜像引用':c?.imageRef || '', '镜像 ID':v.image, 'Compose 项目':c?.project || '', '服务':c?.service || '',
    '工作目录':v.workingDir, '入口程序':c?.entry || '', '入口及参数项数':String(v.arguments), '用户':v.user,
    '环境变量名':c?.environment.join('、') || '', '标签名':c?.labels.join('、') || '',
    '端口映射':c?.portBindings.join('、') || v.ports.join('、'), '网络模式':v.network, '网络':c?.networks.join('、') || '',
    '挂载':v.mounts.map(m=>(m.name || m.type)+' → '+m.destination+' · '+m.access).join('、'),
    '重启策略':v.restart, '内存上限':c?.memory ? (c.memory / 1024 / 1024).toFixed(1)+' MiB':'未设置',
    'CPU 上限':c?.nanoCpus ? String(c.nanoCpus/1e9):'未设置',
    '只读根目录':yes(v.readOnly),'特权':yes(v.privileged),'TTY':yes(c?.tty),'标准输入':yes(c?.openStdin),'健康检查':yes(c?.healthcheck),
  }
}

// A template contains neither environment values nor raw commands/labels.
// JSON is valid YAML. Non-volume mount sources are deliberately excluded.
function template(v:ContainerItem) {
  const exposed = v.config?.portBindings ?? []
  const mounts = v.mounts.filter(m=>m.type==='volume' && m.name && m.access!=='unknown')
  const labels = Object.fromEntries(mounts.map(m=>[m.name,{external:true}]))
  const name = v.config?.service || v.name
  return JSON.stringify({services:{[name]:{
    image:v.config?.imageRef || v.image,container_name:v.name, user:v.user || undefined, working_dir:v.workingDir || undefined,
    restart:v.restart || undefined,read_only:v.readOnly,ports:exposed,
    environment:Object.fromEntries((v.config?.environment ?? []).map(k=>[k,'<填写实际值>'])),
    volumes:mounts.map(m=>m.name+':'+m.destination+':'+m.access),
  }},volumes:labels},null,2)
}

function Comparison({client,inventory,source,hosts}:{client:Client; inventory:ContainerInventory; source:ContainerItem;hosts:ContainerHost[]}) {
  const [hostID,choose]=useState(inventory.host.targetId)
  const [selected,compare]=useState<string>()
  const host=hosts.find(v=>v.targetId===hostID) ?? inventory.host
  const remote=useQuery(client,'containerInventory',target(host),host.targetId!==inventory.host.targetId)
  const rows=host.targetId===inventory.host.targetId?inventory.containers:remote.data?.containers ?? []
  const other=rows.find(v=>v.id===selected)
  const a=fields(source), b=other && fields(other)
  const changes=Object.keys(a).filter(k=>b && b[k]!==a[k])
  return <div className={s.stack}>
    {hosts.length>1 && <Hosts hosts={hosts} host={host} choose={id=>{choose(id);compare(undefined)}} label="对比服务器"/>}
    <Select aria-label="对比容器" placeholder="选择对比容器" value={selected} onChange={compare}
      options={rows.filter(v=>v.id!==source.id||hostID!==inventory.host.targetId).map(v=>({label:v.name,value:v.id}))}/>
    {remote.error && <Alert type="error" title={remote.error}/>}
    {other && !changes.length && <Alert type="success" title="可见配置项一致，变量值和实际命令未参与比较。"/>}
    {other && b && changes.map(k=><div key={k} className={s.note}>
      <strong>{k}</strong>
      <div className={s.code}>{source.name} · {a[k] || '—'}</div>
      <div className={s.code}>{other.name} · {b[k] || '—'}</div>
    </div>)}
  </div>
}

export default function Config({client,item,inventory,hosts}:{client:Client;item:ContainerItem;inventory:ContainerInventory;hosts?:ContainerHost[]}) {
  const [visible,show]=useState(false)
  function download(){
    const url=URL.createObjectURL(new Blob([template(item)],{type:'application/yaml'}))
    const a=document.createElement('a')
    a.href=url
    a.download='compose.template.yaml'
    a.click()
    setTimeout(()=>URL.revokeObjectURL(url),10000)
  }
  return <>
    <Button onClick={()=>show(true)}>查看配置</Button>
    {visible && <Modal title={'容器配置 · '+item.name} open width={800} footer={null} onCancel={()=>show(false)}>
      <Tabs items={[
        {key:'details',label:'当前配置',children:Object.entries(fields(item)).map(([key,value])=>
          <div key={key} className={s.row}><strong>{key}</strong><div className={s.code}>{value || '—'}</div></div>)},
        {key:'compare',label:'配置对比',children:<Comparison client={client} inventory={inventory} source={item} hosts={hosts ?? [inventory.host]}/>},
        {key:'compose',label:'Compose 模板',children:<div className={s.stack}>
          <Alert type="warning" title="仅供编辑参考" description="模板省略实际命令、变量值、宿主机路径、标签与安全配置。请核对网络、端口和镜像引用后再使用。"/>
          <Button onClick={download}>下载模板</Button>
          <Code label="Compose" value={template(item)}/>
        </div>},
      ]}/>
    </Modal>}
  </>
}
