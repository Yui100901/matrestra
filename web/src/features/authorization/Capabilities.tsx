import { useEffect, useState } from 'react'
import { Alert, Button } from 'antd'
import type { Capabilities } from '../../api/generated'
import { reason } from '../../api/client'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { deadline, pointName, roleName, scopeName, type Directory } from './shared'
import s from './access.module.css'

export function Decisions({ result, data }: { result: Capabilities; data?: Directory }) {
  const name = (id: string) => data ? pointName(data, id) : id
  return <div className={s.stack}>
    {result.permissions.length > 0 && <div className={s.summary}>空间权限 · {result.permissions.map(name).join('、')}</div>}
    {result.objects.map(o => <div className={s.group} key={o.module + '/' + o.id}>
      <div className={s.branch}><strong>{scopeName(o.scope)}</strong> · {o.module}</div>
      {o.sources.map((source, i) =>
        <div className={s.point} key={i}>
          <div>
            <strong>{name(source.permission)}</strong>
            <div className={s.muted}>{data ? roleName(data, source.roleId) : source.permission} · {source.groupId ? '组授权' : '直接授权'} · {deadline(source.endsAt)}</div>
            <div className={s.id}>来源 {source.bindingId}</div>
          </div>
          {o.conditional.includes(source.permission) ? <Status tone="warning">需核对审批</Status> : <Status tone="success">可用</Status>}
        </div>)}
    </div>)}
    {!result.permissions.length && !result.objects.length && <Alert type="info" showIcon title="当前没有匹配的授权" />}
  </div>
}

export default function Mine({ client }: Context) {
  const [data, set] = useState<Capabilities>()
  const [error, fail] = useState('')
  const [version, retry] = useState(0)
  useEffect(() => {
    let open = true
    fail('')
    set(undefined)
    void client.call('capabilities', undefined).then(v => { if (open) set(v) })
      .catch(err => { if (open && !client.signal.aborted) fail(reason(err)) })
    return () => { open = false }
  }, [client, version])
  return <>
    <PageHeader title="我的权限" description="仅列出当前空间允许的动作。操作时会再次核对授权和审批状态。"
      actions={<Button onClick={() => retry(v => v + 1)}>刷新权限</Button>} />
    <Panel title="当前有效权限">
      {error ? <Alert showIcon type="error" title={error} /> : data ? <Decisions result={data} /> : <LoadState state="loading" />}
    </Panel>
  </>
}
