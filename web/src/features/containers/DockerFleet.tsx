import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Modal, Select } from 'antd'
import { type Client, reason } from '../../api/client'
import type { Account } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { has } from '../inventory/labels'
import FleetReport from './FleetReport'
import FleetCleanup from './FleetCleanup'
import FleetRecords from './FleetRecords'
import { type Host, type Scan, diagnose } from './fleet'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; server?: string; account?: Account }
const maxServers = 32

// Server access is independent of the project currently open on the page.
export default function DockerFleet(props: Props) {
  const [visible, show] = useState(false)
  if (props.account && (!has(props.account, 'nodes.read') || !has(props.account, 'ssh.read'))) return null
  return <>
    <Button onClick={() => show(true)}>跨服务器诊断</Button>
    {visible && <Modal title="Docker 跨服务器诊断" open width={1000} footer={null} onCancel={() => show(false)}>
      <Workspace {...props} />
    </Modal>}
  </>
}

function Workspace({ client, server, account }: Props) {
  const session = useRead(client, 'me', !account)
  const member = account ?? session.data
  const available = useRead(client, 'serverList')
  const groups = useRead(client, 'nodeGroups', !!member && (has(member, 'nodes.groups') || has(member, 'nodes.approve')))
  const [source, choose] = useState<string>()
  const [mode, display] = useState<'scan' | 'cleanup' | 'records'>('scan')
  const [picked, select] = useState<string[]>(server ? [server] : [])
  const [scans, set] = useState<Scan[]>([])
  const [progress, running] = useState('')
  const [error, fail] = useState('')
  const pending = useRef<AbortController | null>(null)
  useEffect(() => () => pending.current?.abort(), [client])
  const hosts = (available.data ?? []).filter(v => !v.retired)
  const servers = hosts.filter(v => picked.includes(v.id))
  const presets = groups.data?.filter(g => g.servers && !g.retired && g.members.length)
  const group = presets?.find(g => g.id === source)
  const members = group?.members.filter(m => hosts.some(v => v.id === m.id && v.revision === m.revision))
  const busy = !!progress
  const reset = (ids: string[]) => {
    pending.current?.abort()
    set([])
    fail('')
    select(ids)
  }
  async function read(targets: Host[], retry = false) {
    if (busy || !targets.length || targets.length > maxServers) return
    const request = new AbortController()
    pending.current = request
    const stopped = () => client.signal.aborted || request.signal.aborted
    const keep = retry ? scans.filter(v => !targets.some(t => t.id === v.server.id)) : []
    set([])
    fail('')
    running('核对服务器范围')
    try {
      // Freeze only the visible selection. A changed list must not silently
      // follow new group membership or replace an already selected machine.
      const current = await client.call('serverList', undefined, undefined, request.signal)
      if (stopped()) return
      const valid = (v: Host) => current.some(n => !n.retired && n.id === v.id && n.revision === v.revision)
      if (!servers.every(valid)) {
        reset([])
        running('')
        fail('服务器范围或修订已变化，请重新选择。')
        void available.reload()
        void groups.reload()
        return
      }
      const rows: Scan[] = []
      for (const row of keep) {
        if (stopped()) return
        rows.push(row.data ? await diagnose(client, row.server, request.signal, row.data) : row)
      }
      for (const v of targets) {
        if (stopped()) return
        running('正在读取 ' + v.name + ' · ' + (rows.length - keep.length + 1) + ' / ' + targets.length)
        rows.push(await diagnose(client, { id: v.id, name: v.name, revision: v.revision }, request.signal))
      }
      if (!stopped()) set(rows)
    } catch (e) { if (!stopped()) fail(reason(e)) }
    finally { if (!stopped()) running('') }
  }

  if (mode !== 'scan') return <div className={s.stack}>
    <div className={s.actions}>
      <Button onClick={() => { set([]); display('scan') }}>返回诊断</Button>
      <strong>{mode === 'records' ? '回收记录' : '闲置资源回收'} · {servers.length} 台服务器</strong>
      {mode === 'cleanup' && <Button onClick={() => display('records')}>查询回收记录</Button>}
    </div>
    {mode === 'cleanup' ? <FleetCleanup client={client} scans={scans} /> : <FleetRecords client={client} servers={servers} />}
  </div>
  return <div className={s.stack}>
    <div className={s.note}>按服务器授权读取独立接入的 Docker 引擎。选择分组后可以增减服务器，最多选择 {maxServers} 台。</div>
    {available.error && <Alert type="error" title={available.error} action={<Button onClick={() => void available.reload()}>重试</Button>} />}
    {(groups.error || session.error) && <Alert type="warning" title="暂时无法读取分组，可手动选择服务器。" />}
    {!!presets?.length && <div className={s.actions}>
      <Select className={s.grow} aria-label="Docker 服务器分组" placeholder="选择分组" allowClear disabled={busy} value={source}
        options={presets.map(v => ({ value: v.id, label: v.name + ' · ' + v.members.length + ' 台' }))} onChange={choose} />
      <Button disabled={busy || !members?.length || members.length > maxServers}
        onClick={() => members && reset(members.map(m => m.id))}>选用分组成员</Button>
      {!!group && group.members.length !== members?.length && <span className={s.muted}>已排除不可用或修订不符的成员</span>}
      {!!members && members.length > maxServers && <span className={s.muted}>分组超过 {maxServers} 台，请分批手选。</span>}
    </div>}
    <div className={s.actions}>
      <Select mode="multiple" className={s.grow} aria-label="选择诊断服务器" placeholder="按名称或标签选择服务器" allowClear maxCount={maxServers}
        showSearch={{ optionFilterProp: 'label' }} loading={!available.data && !available.error} disabled={busy}
        value={servers.map(v => v.id)} onChange={reset}
        options={hosts.map(v => ({ value: v.id, label: [v.name, ...v.profile.tags].join(' · ') }))} />
      <Button type="primary" disabled={busy || !servers.length} onClick={() => void read(servers)}>开始诊断</Button>
      <Button disabled={busy || !servers.length} onClick={() => display('records')}>查询回收记录</Button>
    </div>
    {busy && <div className={s.actions} role="status">{progress}
      <Button onClick={() => { pending.current?.abort(); running('') }}>停止后续采集</Button>
    </div>}
    {error && <Alert type="error" title={error} />}
    {scans.some(v => v.canImage && v.data) && <div>
      <Button onClick={() => display('cleanup')}>闲置资源回收</Button>
    </div>}
    {!!scans.length && <FleetReport client={client} scans={scans} retry={values => void read(values, true)} />}
  </div>
}
