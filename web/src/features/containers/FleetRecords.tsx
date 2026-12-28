import { useEffect, useState } from 'react'
import { Alert, Button, Input } from 'antd'
import { type Client, reason } from '../../api/client'
import type { ContainerOperation } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { Code, Summary } from './Common'
import RecordView from './Record'
import type { Host } from './fleet'
import s from '../../patterns/Fields.module.css'

export type Entry = { server: Host; op: ContainerOperation }
type Props = { client: Client; servers: Host[] }

export function validCleanup(server: Host, op: ContainerOperation) {
  return !!op.batchId && !op.projectId && !op.host.projectId && op.host.targetId === 'server.' + server.id &&
    (op.kind === 'remove' || op.kind === 'remove_volume')
}

export function FleetRecord({ client, entry, back }: {
  client: Client; entry: Entry; back: () => void
}) {
  const { server, op } = entry
  const record = useQuery(client, 'serverDockerRecords', { serverId: server.id, id: op.id, offset: 0 })
  const item = record.data?.items[0]
  if (!record.data && !record.error) return <LoadState state="loading" />
  if (!item || !validCleanup(server, item) || item.id !== op.id || item.batchId !== op.batchId)
    return <Alert type="error" title={record.error || '该操作已不可见。'} action={<Button onClick={back}>返回批次</Button>} />
  return <div className={s.stack}>
    <strong>{server.name} · 逐项核对</strong>
    <RecordView client={client} item={item} hosts={[item.host]} back={back} backLabel="返回批次" reload={record.reload}
      open={record.reload} quick={false} consumed={() => {}} />
  </div>
}

type Result = {
  rows: Entry[]
  unavailable: string[]
  more: boolean
}

export default function FleetRecords({ client, servers }: Props) {
  const [entry, open] = useState<Entry>()
  const [offset, move] = useState(0)
  const [version, refresh] = useState(0)
  const [filter, search] = useState('')
  const [result, set] = useState<Result>()
  const key = JSON.stringify(servers.map(({ id, revision, name }) => ({ id, revision, name })))
  useEffect(() => {
    if (entry) return
    const request = new AbortController()
    const signal = request.signal
    const live = () => !signal.aborted && !client.signal.aborted
    async function read() {
      const rows: Entry[] = []
      const unavailable: string[] = []
      let more = false
      const selected = JSON.parse(key) as Host[]
      for (const server of selected) {
        if (!live()) return
        try {
          const page = await client.call('serverDockerRecords', { serverId: server.id, id: '', offset }, undefined, signal)
          more ||= page.more
          for (const op of page.items) if (validCleanup(server, op)) rows.push({ server, op })
        } catch (e) { unavailable.push(server.name + ' · ' + reason(e)) }
      }
      rows.sort((a, b) => b.op.createdAt - a.op.createdAt)
      if (live()) set({ rows, unavailable, more })
    }
    set(undefined)
    void read()
    return () => request.abort()
  }, [client, key, offset, version, entry])
  if (entry) return <FleetRecord client={client} entry={entry} back={() => { set(undefined); open(undefined) }} />
  const groups = new Map<string, Entry[]>()
  const needle = filter.trim().toLowerCase()
  for (const row of result?.rows ?? []) {
    const { op, server } = row
    const id = op.batchId!
    if (![id, server.name, op.name, op.image, op.applicant, op.id].some(v => v.toLowerCase().includes(needle))) continue
    const members = groups.get(id) ?? []
    members.push(row)
    groups.set(id, members)
  }
  return <div className={s.stack}>
    <div className={s.muted}>按所选服务器分别读取第 {offset + 1} 至 {offset + 50} 条操作中的回收记录。仅显示当前可见的批次成员。</div>
    <div className={s.actions}>
      <Input className={s.grow} aria-label="筛选回收记录" placeholder="批次、服务器、操作人或资源标识"
        value={filter} onChange={e => search(e.target.value)} allowClear />
      <Button onClick={() => refresh(v => v + 1)}>刷新批次</Button>
    </div>
    {!result ? <LoadState state="loading" /> : <>
      {result.unavailable.map(v => <Alert key={v} type="warning" title={v} />)}
      {!groups.size && <span className={s.muted}>本页没有可见的回收记录。</span>}
      {[...groups].map(([id, entries]) => <div key={id}>
        <Code label="回收批次" value={id} />
        {entries.map(row => <div className={s.row} key={row.op.id}>
          <strong>{row.server.name}</strong>
          <Summary item={row.op} />
          <Button onClick={() => open(row)}>核对操作</Button>
        </div>)}
      </div>)}
      {(!!offset || result.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - 50)}>较新记录</Button>
        <Button disabled={!result.more} onClick={() => move(offset + 50)}>更早记录</Button>
      </div>}
    </>}
  </div>
}
