import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { OpsPreview, Server } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { Panel } from '../../ui'
import { fresh } from './Definition'
import Impact, { warning } from './Impact'
import { Exclusions } from './GroupSource'
import { validRelativePath } from './fileChanges'
import s from '../../patterns/Fields.module.css'

export default function ServerConfigFiles({ client, server }: { client: Client; server: Server }) {
  const { links, navigate } = useNavigation()
  const destination = links.find(v => v.id === 'ops')
  const account = useRead(client, 'me')
  const can = (permission: string) => !!account.data?.scoped.includes(permission)
  const files = can('ops.file_read') || can('ops.file_write')
  const settings = useQuery(client, 'opsSettings', { id: server.id }, files && can('ops.configure'))
  const servers = useRead(client, 'serverList', files && can('nodes.read'))
  const teams = useRead(client, 'nodeGroups', files && !!account.data?.permissions.some(p => p === 'nodes.groups' || p === 'nodes.approve'))
  const plans = useRead(client, 'opsList', files)
  const [path, change] = useState('')
  const [others, compare] = useState<string[]>([])
  const [review, confirm] = useState<OpsPreview>()
  const nodes = [server.id, ...others]
  const check = useQuery(client, 'opsExpand', { snapshotId: '', nodes, kind: 'read', scheduled: false }, can('ops.file_read'))
  const { run, busy, error, clear } = useAction()
  const active = useRef(false)
  useEffect(() => { active.current = true; return () => { active.current = false } }, [])
  if (account.error) return <Alert type="error" title={account.error} action={<Button onClick={() => void account.reload()}>重新加载</Button>} />
  if (!account.data) return <div className={s.muted}>正在读取文件权限…</div>
  if (!files || !destination) return <Alert type="warning" title="未获得配置文件操作权限。" />
  const root = settings.data?.policy.root || settings.data?.baseRoot
  const allowed = validRelativePath(path)
  const saved = plans.data?.plans.filter(({ definition: d }) => d.nodes.includes(server.id) && ['read', 'write'].includes(d.kind)) ?? []
  const choices = servers.data?.filter(v => v.kind === 'server' && !v.retired && v.id !== server.id)
  const groups = teams.data?.filter(g => g.servers && !g.retired && g.members.some(m => m.id === server.id))
  const checked = check.data?.targets.length === nodes.length && !check.data.excluded.length
  async function submit(plan: OpsPreview, token?: string) {
    const receipt = await client.call('opsApply', { id: plan.id, token })
    if (!active.current || client.signal.aborted) return
    confirm(undefined)
    if (destination && receipt.runId) navigate(destination.href + '?' + new URLSearchParams({ run: receipt.runId }))
  }
  const read = () => void run(async () => {
    const result = await client.call('opsPreview', { action: 'run', requestId: newRequestId(), run: { id: '', revision: 0 },
      node: '', evidence: '', outcome: '', definition: { ...fresh('read'), nodes, path,
        batches: [1, ...Array.from({ length: Math.ceil(others.length / 8) }, (_, i) => Math.min(8, others.length - i * 8))],
        name: '配置核对 · ' + path.slice(-36) } })
    if (!active.current || client.signal.aborted) return
    if (result.requiresConfirmation || result.requiresProof) confirm(result)
    else await submit(result)
  })
  return <Panel title="配置文件" extra={can('ops.configure') && <PageLink to="ops" params={{ settings: server.id }} label="设置文件根目录" />}>
    <div className={s.stack} inert={busy}>
      {settings.data && (root ? <div className={s.code}>当前文件根目录 {root}</div> :
        <Alert type="warning" title="先设置这台服务器的受控文件根目录。" />)}
      {can('ops.file_read') && <>
        <div className={s.fields}>
          <label className={s.field}>配置文件相对路径<Input maxLength={200} placeholder="app/settings.ini" value={path}
            onChange={e => { change(e.target.value); clear() }} /></label>
          <div className={s.field}>同时对比其他服务器
            <Select aria-label="对比其他服务器" mode="multiple" maxCount={31} value={others} onChange={value => { clear(); compare(value) }}
              showSearch={{ optionFilterProp: 'label' }} placeholder="仅查看本机可留空"
              options={choices?.map(v => ({ value: v.id, label: v.name + ' · ' + v.id.slice(0, 6) }))} />
          </div>
        </div>
        {!!groups?.length && <div className={s.field}>从本机所属分组选择
          <Select<string> aria-label="按分组选择对比服务器" value={null} placeholder="用当前组成员替换对比清单"
            options={groups.map(g => ({ value: g.id, label: g.name + ' · ' + g.members.length + ' 台' + (g.members.length > 32 ? '（超过 32 台）' : ''),
              disabled: g.members.length > 32 || !g.members.every(m => m.id === server.id || choices?.some(v => v.id === m.id)) }))}
            onChange={(id: string) => {
              const group = groups.find(g => g.id === id)
              if (!group) return
              clear()
              compare(group.members.map(m => m.id).filter(id => id !== server.id))
            }} />
          <small className={s.muted}>只采用当前可见的成员清单。分组变化后请重新选择，无法完整读取或超过 32 台的分组不可选。</small>
        </div>}
        {check.data?.excluded.length ? <Exclusions rows={check.data.excluded} /> : null}
        {(check.error || !!check.data && !checked) && <Alert type="warning" title={check.error || '所选服务器未全部通过检查，请调整清单。'}
          action={<Button onClick={check.reload}>重新检查</Button>} />}
        {path && !allowed && <div className={s.problem}>路径各段以字母或数字开头，可含点、下划线、短横线，每段最多 80 个字符。</div>}
        <div className={s.muted}>先读 {server.name}，再对照其他服务器相同相对路径的文件。仅支持 16 KiB 以内的非敏感 UTF-8 文本。结果页可导入参考文件、核对差异并预检变更。</div>
        <div className={s.actions}><Button type="primary" disabled={!allowed || !checked || !!settings.data && !root} loading={busy}
          onClick={read}>{others.length ? '读取并对比 ' + nodes.length + ' 台' : '读取配置文件'}</Button>
          {can('ops.file_write') && <PageLink to="ops" params={{ nodes: nodes.join(','), kind: 'write' }} label={others.length ? '向所选服务器新建分发' : '新建文件分发'} />}
        </div>
      </>}
      {!can('ops.file_read') && can('ops.file_write') && <PageLink to="ops" params={{ nodes: server.id, kind: 'write' }} label="新建文件分发" />}
      {(error || settings.error || plans.error || servers.error) && <Alert type="error" title={error || settings.error || plans.error || servers.error} />}
      {!!saved.length && <details><summary>关联配置方案 · {saved.length}</summary>
        {saved.map(({ definition: d }) => <div className={s.row} key={d.id}>
          <div className={s.grow}><strong>{d.name}</strong> · {d.kind === 'read' ? '读取' : '分发'} · {d.nodes.length} 台
            <div className={s.code}>{d.path}</div>
          </div>
          {can('ops.file_read') && <Button onClick={() => { clear(); change(d.path) }}>使用路径</Button>}
          <PageLink to="ops" params={{ plan: d.id }} label="方案和执行记录" />
        </div>)}
      </details>}
    </div>
    {review && <Sensitive client={client} title="核对配置文件读取" danger={warning(review)}
      {...(review.requiresProof ? { verify: proof => client.call('opsReview', { proof, id: review.id }) } :
        { acknowledge: () => client.call('opsReview', { id: review.id }) })}
      submit={token => submit(review, token)} close={() => confirm(undefined)}>
      <Impact review={review} actor={account.data?.member.displayName || ''} />
    </Sensitive>}
  </Panel>
}
