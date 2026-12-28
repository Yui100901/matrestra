import { useEffect, useMemo, useRef, useState } from 'react'
import { Alert, Button, Checkbox, Input, Select, Tag } from 'antd'
import { type Client, reason } from '../../api/client'
import { newRequestId } from '../../api/requestId'
import { Code, stamp, Summary, target } from './Common'
import { type Entry, FleetRecord, validCleanup } from './FleetRecords'
import { type Resource, type Scan, diagnose, resources, size } from './fleet'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; scans: Scan[] }
type Result = { resource: Resource; entry?: Entry; error?: string; unreadable?: boolean }
class ResourceError extends Error {}

const maxResources = 50

// Membership in the UI selection is not permission to remove. Contact the
// same engine again before creating per-object server-side plans. The server
// then checks grants, references and retention at preview and execution.
async function preview(client: Client, batchId: string, item: Resource, before: Scan, now: Scan, signal: AbortSignal): Promise<Entry> {
  const host = now.data?.host
  const prior = before.data?.host
  if (now.error) throw new ResourceError(now.error)
  if (!host || !prior || host.engine !== prior.engine || host.revision !== prior.revision || host.fingerprint !== prior.fingerprint ||
    host.policyRevision !== prior.policyRevision || host.credentialVersion !== prior.credentialVersion) {
    throw new ResourceError('服务器接入已变化，请重新诊断。')
  }
  const current = resources(now).find(v => v.key === item.key)
  if (!current || current.identity !== item.identity || current.created !== item.created || JSON.stringify(current.labels) !== JSON.stringify(item.labels)) {
    throw new ResourceError('资源标识或标签已变化，请重新诊断。')
  }
  if (current.blocked) throw new ResourceError(current.blocked)
  const image = item.type === 'image'
  const kind = image ? 'remove' : 'remove_volume'
  const op = await client.call('containerPreview', {
    batchId, target: target(host), kind, volumeIdentity: item.identity, image: image ? item.id : '', name: image ? '' : item.id, packageId: '', containerId: '',
    reason: image ? '跨服务器回收空闲镜像' : '跨服务器回收空闲卷',
  }, undefined, signal)
  if (!validCleanup(item.server, op) || op.kind !== kind || op.host.engine !== host.engine || op.host.revision !== host.revision ||
    (image ? op.image !== item.id : op.name !== item.id || op.configuration !== item.identity))
    throw new ResourceError('预检返回的资源与所选项不一致，请检查回收记录。')
  return { server: item.server, op }
}

function Candidates({ items, proceed }: { items: Resource[]; proceed: (selected: Resource[]) => void }) {
  const [filter, search] = useState('')
  const [age, keep] = useState(0)
  const [offset, page] = useState(0)
  const [picked, select] = useState<string[]>([])
  const [at] = useState(Date.now)
  const allowed = items.filter(v => !v.blocked && (v.type !== 'image' || !age || !!v.created && v.created <= at - age * 86400000))
  const selected = allowed.filter(v => picked.includes(v.key))
  const needle = filter.trim().toLowerCase()
  const visible = allowed.filter(v => [v.server.name, v.name, v.id, ...v.labels].some(t => t.toLowerCase().includes(needle)))
  const toggle = (v: Resource) => select(old => old.includes(v.key) ? old.filter(k => k !== v.key) : [...old, v.key])
  return <div className={s.stack}>
    <Alert type="warning" title="仅生成预检，稍后逐项确认"
      description="删除卷会永久丢失文件。仅选择已核对用途和备份的资源。系统卷、受保护或仍被引用的资源不列入候选。" />
    <div className={s.fields}>
      <Input aria-label="筛选回收候选" allowClear value={filter} placeholder="服务器、镜像标签、卷名或标识"
        onChange={e => { page(0); search(e.target.value) }} />
      <Select aria-label="镜像保留期" value={age} onChange={v => { keep(v); select([]); page(0) }}
        options={[0, 7, 30, 90].map(v => ({ value: v, label: v ? '保留最近 ' + v + ' 天和时间未知的镜像' : '不限镜像创建时间' }))} />
    </div>
    <div>
      {visible.slice(offset, offset + 20).map(v => <div key={v.key} className={s.row}>
        <Checkbox checked={picked.includes(v.key)} disabled={!picked.includes(v.key) && picked.length >= maxResources}
          onChange={() => toggle(v)}>{v.server.name} · {v.type === 'image' ? '镜像' : '卷'} · {v.name}</Checkbox>
        <div className={s.grow}>
          <div>占用 {size(v.bytes)}{!!v.created && ' · ' + stamp(v.created)}</div>
          {v.type === 'image' && <div className={s.code}>{v.id}</div>}
        </div>
      </div>)}
      {!visible.length && <span className={s.muted}>没有符合条件的资源。</span>}
    </div>
    {visible.length > 20 && <div className={s.actions}>
      <Button disabled={!offset} onClick={() => page(offset - 20)}>上一页</Button>
      {offset + 1}–{Math.min(offset + 20, visible.length)} / {visible.length}
      <Button disabled={offset + 20 >= visible.length} onClick={() => page(offset + 20)}>下一页</Button>
    </div>}
    <div className={s.actions}>
      <strong>已选 {selected.length} / {maxResources} 项 · 含 {selected.filter(v => v.type === 'volume').length} 个卷</strong>
      <Button disabled={!selected.length} onClick={() => select([])}>清空已选</Button>
      <Button type="primary" disabled={!selected.length} onClick={() => proceed(selected)}>预检所选资源</Button>
    </div>
  </div>
}

function message(e: unknown) {
  return e instanceof ResourceError ? e.message : reason(e)
}

export default function FleetCleanup({ client, scans }: Props) {
  const items = useMemo(() => scans.flatMap(resources), [scans])
  const [batchId] = useState(newRequestId)
  const [results, show] = useState<Result[]>([])
  const [busy, pending] = useState('')
  const [entry, open] = useState<Entry>()
  const controller = useRef<AbortController | null>(null)
  useEffect(() => () => controller.current?.abort(), [client])

  async function check(selected: Resource[]) {
    if (busy || !selected.length || selected.length > maxResources) return
    const request = new AbortController()
    controller.current = request
    const done = () => request.signal.aborted || client.signal.aborted
    const rows = results.filter(row => !selected.some(v => v.key === row.resource.key))
    const current = new Map<string, Scan>()
    for (const resource of selected) {
      if (done()) return
      const server = resource.server
      pending('预检 ' + server.name + ' · ' + resource.name)
      try {
        const source = scans.find(row => row.server.id === server.id)!
        if (!current.has(server.id)) current.set(server.id, await diagnose(client, server, request.signal))
        if (done()) return
        const entry = await preview(client, batchId, resource, source, current.get(server.id)!, request.signal)
        rows.push({ resource, entry })
      } catch (e) { rows.push({ resource, error: message(e) }) }
      if (!done()) show([...rows])
    }
    if (!done()) pending('')
  }

  async function refresh(item: Entry) {
    open(undefined)
    pending('读取最新状态')
    try {
      const page = await client.call('serverDockerRecords', { serverId: item.server.id, id: item.op.id, offset: 0 })
      const op = page.items[0]
      if (!op || !validCleanup(item.server, op) || op.id !== item.op.id || op.batchId !== item.op.batchId)
        throw new ResourceError('该操作已不可见。')
      show(old => old.map(row => row.entry === item ? { ...row, entry: { ...item, op } } : row))
    } catch (e) {
      show(old => old.map(row => row.entry === item ? { resource: row.resource, error: message(e), unreadable: true } : row))
    } finally { pending('') }
  }

  if (entry) return <FleetRecord client={client} entry={entry} back={() => void refresh(entry)} />
  const failed = results.filter(v => v.error && !v.unreadable)
  const id = results.find(v => v.entry)?.entry?.op.batchId
  return <div className={s.stack}>
    {busy && <span role="status">{busy}</span>}
    {!busy && !results.length && <Candidates items={items} proceed={values => void check(values)} />}
    {id && <Code label="回收批次" value={id} />}
    {!!results.length && <>
      <div className={s.actions}>
        <strong>已有记录 {results.filter(v => v.entry).length} 项 · 预检失败 {failed.length} 项</strong>
        {!!failed.length && <Button disabled={!!busy} onClick={() => void check(failed.map(v => v.resource))}>重新预检失败项</Button>}
      </div>
      <div className={s.muted}>请逐项核对并确认执行。提交结果不明时先查询回收记录，避免重复提交。</div>
      {results.map(row => <div className={s.row} key={row.resource.key}>
        <strong>{row.resource.server.name} · {row.resource.name}</strong>
        {row.error && <Tag color="red">{row.error}</Tag>}
        {row.entry && <>
          <Summary item={row.entry.op} />
          <Button disabled={!!busy} onClick={() => open(row.entry)}>核对操作</Button>
        </>}
      </div>)}
    </>}
  </div>
}
