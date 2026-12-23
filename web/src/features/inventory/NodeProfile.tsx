import { useEffect, useState } from 'react'
import { Alert, Button, Modal } from 'antd'
import { reason, type Client } from '../../api/client'
import type { NodeDetail, NodeEndpoint } from '../../api/generated'
import { Details } from '../../patterns/Review'
import { LoadState } from '../../ui'
import { Contract } from './Schema'
import s from '../../patterns/Fields.module.css'

export function Addresses({ endpoints }: { endpoints: NodeEndpoint[] }) {
  if (!endpoints.length) return <span className={s.muted}>未配置端点</span>
  return <>{endpoints.map((e, i) => <div className={s.row} key={e.id || i}>
    <div className={s.grow}><strong>{e.label}</strong> · {e.transport.toUpperCase()} · {e.host} · 端口 {e.port}
      {e.id && <div className={s.code}>{e.id}</div>}
      {!!e.capabilities.length && <div>{e.capabilities.join('、')}</div>}
    </div>
  </div>)}</>
}

export function NodeProfile({ detail }: { detail: NodeDetail }) {
  return <>
    <Details values={[['固定标识', detail.id], ['类型标识', detail.typeId], ['类型版本', String(detail.version)]]} />
    <Contract value={detail.schema} />
    <Addresses endpoints={detail.endpoints} />
  </>
}

export function NodeDialog({ client, id, close }: { client: Client; id: string; close: () => void }) {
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
      detail ? <div className={s.stack}><strong>{detail.name}</strong><NodeProfile detail={detail} /></div> :
        <LoadState state="loading" />}
  </Modal>
}
