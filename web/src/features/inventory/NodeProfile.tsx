import { useEffect, useState } from 'react'
import { Alert, Button, Modal } from 'antd'
import { reason, type Client } from '../../api/client'
import type { NodeDetail, NodeEndpoint } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { useQuery } from '../../patterns/useQuery'
import { Details } from '../../patterns/Review'
import { LoadState } from '../../ui'
import { typeTitle } from './labels'
import { Contract } from './Schema'
import s from '../../patterns/Fields.module.css'

export function Addresses({ endpoints }: { endpoints: NodeEndpoint[] }) {
  if (!endpoints.length) return <span className={s.muted}>未配置端点</span>
  return <>{endpoints.map((e, i) => <div className={s.row} key={e.id || i}>
    <div className={s.grow}><strong>{e.label}</strong> · {e.transport.toUpperCase()} · {e.host} · 端口 {e.port}
      {e.id && <div><CopyableID value={e.id} label="复制端点标识" /></div>}
      {!!e.capabilities.length && <div>{e.capabilities.join('、')}</div>}
    </div>
  </div>)}</>
}

type TypeAccess = { client: Client; canReadType: boolean }
export function NodeProfile({ detail, client, canReadType, typeName }: TypeAccess & { detail: NodeDetail; typeName?: string }) {
  // A node can pin an older version than the type directory currently shows.
  const definition = useQuery(client, 'nodeVersion', { id: detail.typeId, version: detail.version }, canReadType && !typeName)
  const name = typeName || (definition.data && typeTitle(definition.data))
  return <>
    <Details values={[
      ['节点类型', <>{name && <strong>{name} </strong>}<CopyableID value={detail.typeId} label="复制类型标识" /></>],
      ['类型版本', String(detail.version)],
      ['固定标识', <CopyableID value={detail.id} label="复制节点标识" />],
    ]} />
    <Contract value={detail.schema} />
    <Addresses endpoints={detail.endpoints} />
  </>
}

export function NodeDialog({ client, id, close, canReadType }: TypeAccess & { id: string; close: () => void }) {
  const [detail, show] = useState<NodeDetail>()
  const [error, fail] = useState('')
  useEffect(() => {
    let live = true
    void client.call('nodeDetail', { id }).then(v => { if (live) show(v) })
      .catch(err => { if (live && !client.signal.aborted) fail(reason(err)) })
    return () => { live = false }
  }, [id, client])
  return <Modal open title="节点详情" onCancel={close} footer={<Button onClick={close}>关闭详情</Button>}>
    {error ? <Alert type="error" showIcon title={error} /> :
      detail ? <div className={s.stack}><strong>{detail.name}</strong><NodeProfile detail={detail} client={client} canReadType={canReadType} /></div> :
        <LoadState state="loading" />}
  </Modal>
}
