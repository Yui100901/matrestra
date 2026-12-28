import { useState } from 'react'
import { Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { RuntimeLocation, SystemUnit, UnitCommand } from '../../api/generated'
import Sensitive from '../../patterns/Sensitive'
import s from '../../patterns/Fields.module.css'

const actions: Record<string,string> = { start:'启动', stop:'停止', restart:'重启' }
export const unitStates: Record<string,string> = { active:'运行中', failed:'失败', inactive:'已停止', activating:'启动中', deactivating:'停止中' }

export function UnitStatus({ item }: { item: SystemUnit }) {
  return <Tag color={item.active==='active'?'green':item.active==='failed'?'red':undefined}>
    {unitStates[item.active] || item.active} · {item.sub}
  </Tag>
}

export function UnitControl({ client, item, node, name, location, done }: {
  client: Client; item: SystemUnit; node: string; name?: string; location?: RuntimeLocation; done: (result:string) => void
}) {
  const [operation, review] = useState<UnitCommand>()
  return <>
    {(item.active==='active' ? ['restart','stop'] : ['start']).map(action=><Button key={action} danger={action==='stop'}
      onClick={()=>review({nodeId:node,unit:item.unit,action,location})}>{actions[action]}</Button>)}
    {operation && operation.nodeId===node && operation.unit===item.unit &&
      <Sensitive client={client} title={actions[operation.action]+'系统服务'}
        danger="操作可能中断服务，执行结果不明确时请先刷新核对。" close={()=>review(undefined)}
        acknowledge={()=>client.call('sshServiceReview',operation)}
        submit={async token=>{
          await client.call('sshServiceControl',{command:operation,token})
          review(undefined)
          done(operation.unit+' 已执行'+actions[operation.action])
        }}>
        <div className={s.wrap}>{name} · {operation.unit} · {actions[operation.action]}</div>
      </Sensitive>}
  </>
}
