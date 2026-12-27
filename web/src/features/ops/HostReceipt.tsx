import { useEffect, useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import type { OpsDetail, SSHBinding } from '../../api/generated'
import { type Client, reason } from '../../api/client'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import CommandOutput, { results } from './CommandOutput'
import s from '../../patterns/Fields.module.css'

export function HostTarget({ data }: { data: OpsDetail }) {
  const b = data.host
  const target = data.targets[0]
  if (!b || !target) return null
  return <div className={s.note}>
    <strong>{target.name}</strong> · {data.definition.command}
    {data.definition.preset && ' · 参数组 ' + data.definition.preset}
    <div>执行身份 {b.user}@{b.address} · 接入修订 {target.bindingRevision}</div>
    <div className={s.code}>执行时指纹 {b.fingerprint}</div>
    <PageLink to="audit" label="查看相关审计" params={{ cause: b.cause }} />
  </div>
}

export default function HostReceipt({ client, id, binding, finish }: {
  client: Client; id: string; binding: SSHBinding; finish: (value: string) => void
}) {
  const [version, reread] = useState(0)
  const [data, show] = useState<OpsDetail>()
  const [error, fail] = useState('')
  const node = binding.nodeId
  useEffect(() => {
    let live = true, timer: number | undefined
    fail('')
    async function load() {
      try {
        const next = await client.call('opsDetail', { id, revision: 0 })
        if (!live || client.signal.aborted) return
        if (next.summary.id !== id || next.summary.hostNode !== node || next.results.length !== 1 ||
          next.results[0]?.node !== node || next.targets.length !== 1 || next.targets[0]?.node !== node || !next.host) {
          show(undefined)
          fail('这条记录不属于当前服务器。')
          return
        }
        show(next)
        if (next.summary.status === 'running') timer = window.setTimeout(load, 1200)
        else finish(id + '-' + next.summary.revision)
      } catch (err) {
        if (!live || client.signal.aborted) return
        show(undefined)
        fail(reason(err))
      }
    }
    void load()
    return () => { live = false; window.clearTimeout(timer) }
  }, [client, id, node, version, finish])
  const v = data?.results[0]
  const status = data?.summary.status === 'blocked' ? 'blocked' : v?.status
  const moved = data && (data.targets[0]?.bindingRevision !== binding.revision ||
    data.targets[0]?.nodeRevision !== binding.nodeRevision || binding.state !== 'trusted')
  return <section className={s.stack} aria-label="单机执行回执">
    <div className={s.actions}>
      <strong>执行编号</strong><CopyableID value={id} label="复制执行编号" />
      <Button onClick={() => reread(n => n + 1)}>刷新回执</Button>
    </div>
    {error ? <Alert type="error" title={error} /> : !data || !v || !status ? <div>正在获取执行记录…</div> : <>
      <div role="status"><Tag color={status === 'success' ? 'green' : 'orange'}>{results[status] ?? status}</Tag>
        {new Date(data.summary.startedAt).toLocaleString('zh-CN')}</div>
      {moved && <Alert type="warning" title="这是之前的连接记录，当前主机或绑定已变化。" />}
      <HostTarget data={data} />
      {data.summary.status === 'running' ? <span className={s.muted}>只刷新回执，关闭页面不会重发命令。</span> :
        <CommandOutput result={{ ...v, status }} />}
      <div><PageLink to="ops" label="在分批运维查看" params={{ run: id }} /></div>
    </>}
  </section>
}
