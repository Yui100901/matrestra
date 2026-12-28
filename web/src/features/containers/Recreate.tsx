import { useState } from 'react'
import { Alert, Button, Modal, Select } from 'antd'
import type { ContainerInventory, ContainerItem } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { Code, Mounts, target } from './Common'
import s from '../../patterns/Fields.module.css'

const blocked:Record<string,string> = {
  state:'需处于运行或已停止状态。', reserved:'这是重建时保留的容器，请在原操作记录中核对。',
  security:'特权、共享命名空间或特殊安全策略不能自动复制。',
  network:'自定义网络、动态端口或特殊 DNS 配置需在部署来源中调整。',
  mount:'仅支持通过 --mount 显式指定的本地命名卷。',
  restart:'请先调整自动重启策略，确保停用后的旧实例不会自行启动。',
}

export default function Recreate({ client, inventory, item, open }: {
  client: Client; inventory: ContainerInventory; item: ContainerItem; open:(id:string)=>void
}) {
  const [visible, show] = useState(false)
  const [image, select] = useState(item.image)
  const {run, error, busy, clear} = useAction()
  const reason = item.config?.blocked
  if (!item.config) return null
  const images = inventory.images.filter(v => v.platform === inventory.host.platform)
  const prepare = () => void run(async () => {
    const plan = await client.call('containerPreview', { target:target(inventory.host), kind:'recreate',
      image, containerId:item.id, name:'', packageId:'', reason:'按原配置重建容器并保留旧实例' })
    show(false)
    open(plan.id)
  })
  return <>
    <Button onClick={() => { clear(); select(item.image); show(true) }}>重建容器</Button>
    {visible && <Modal open title={'重建容器 · ' + item.name} onCancel={() => show(false)} closable={!busy}
      mask={{closable:false}} keyboard={!busy} footer={<div className={s.actions}>
        {!reason && <Button type="primary" loading={busy} onClick={prepare} disabled={!images.some(i=>i.id===image)}>预览重建</Button>}
        <Button disabled={busy} onClick={() => show(false)}>关闭</Button>
      </div>}>
      <div className={s.stack}>
        <Code label="原镜像" value={item.image}/>
        {reason ? <Alert type="warning" showIcon title="此容器暂不支持自动重建" description={blocked[reason]}/> : <>
          <label className={s.field}>本机目标镜像
            <Select aria-label="本机目标镜像" showSearch={{optionFilterProp:'label'}} value={image} disabled={busy} onChange={select}
              options={images.map(i=>({value:i.id,label:(i.tags[0] || '无标签')+' · '+i.id.slice(7,19)}))}/>
          </label>
          <Code label="目标镜像" value={image}/>
          <Alert type="warning" showIcon title={item.state==='running' ? '服务将短暂中断' : '新容器创建后保持停止'}
            description="原容器会改名保留，可在重建记录中恢复。新容器沿用原启动配置、环境变量和命名卷，请仅使用可信镜像。容器可写层不会复制，共用卷内的数据变更无法回滚。"/>
          <div>运行用户　{item.user || '镜像默认'} · {item.network || '默认网络'}</div>
          <div>端口　{item.config.portBindings.join('、') || '未映射'}</div>
          <div>环境变量名　{item.config.environment.join('、') || '无'}</div>
          <Mounts items={item.mounts}/>
          {error && <Alert type="error" title={error} description="请刷新清单，核对服务器允许的运行用户、镜像架构、卷和权限。"/>}
        </>}
      </div>
    </Modal>}
  </>
}
