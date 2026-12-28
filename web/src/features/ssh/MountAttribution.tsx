import { useState } from 'react'
import { Alert, Button, Modal, Pagination, Select, Spin, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { SSHMountObject, SSHMountQuery } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { bytes } from './ServerInfo'
import type { Sources } from './DirectoryOwnership'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = {
  workspace: '构建工作区', deployment: '部署目录', artifact: '产物副本', ops: '运维目录',
  image: '镜像独有层', shared_layer: '镜像共享层', volume: '数据卷',
}
const states: Record<string, string> = {
  missing: '路径已不存在', changed: '扫描期间发生变化', budget: '超出扫描上限', unreadable: '无法安全读取',
  temporary: '默认临时工作区无法定位', unverified: '存储位置未核实', shared: '全部计入共享层', unknown: '未测得',
}
const notes: Record<string, string> = {
  identity: '挂载标识、容量或用量无法核实，请重新采样后再试。',
  engine: '未能读取容器引擎，镜像和卷未计入。',
  limited: '本次达到登记项或路径上限，仅核对部分对象。',
  scan: '目录核对未完成，请检查连接与服务器上的 Python 3 环境。',
  unmeasured: '当前没有可定位的授权目录。',
}
const compact = (name: string) => name.startsWith('sha256:') ? name.slice(7, 19) : name

function Related({ item, sources, server }: { item: SSHMountObject; sources: Sources; server: string }) {
  if (item.projectId && sources.delivery) {
    const scope = { project: item.projectId, tab: 'delivery', environment: item.environment ?? '' }
    if (item.artifact) return <PageLink to="projects" newTab label="查看产物" params={{ ...scope, panel: 'outputs', artifact: item.artifact }} />
    if (item.deployment) return <PageLink to="projects" newTab label="查看部署" params={{ ...scope, panel: 'deploy', deployment: item.deployment }} />
    if (item.buildId) return <PageLink to="projects" newTab label="查看构建" params={{ ...scope, panel: 'builds', build: item.buildId }} />
  }
  if (item.kind === 'ops' && sources.ops) return <PageLink to="ops" newTab params={{ settings: server }} label="运维目录" />
  return null
}

export default function MountAttribution({ client, query, server, sources, close }: {
  client: Client; query: SSHMountQuery; server: string; sources: Sources; close: () => void
}) {
  const { data, error, reload } = useQuery(client, 'sshMountAttribution', query)
  const [kind, select] = useState('')
  const [page, change] = useState(1)
  const all = data?.items ?? []
  const rows = all.filter(item => !kind || item.kind === kind)
    .sort((a, b) => (b.bytes ?? -1) - (a.bytes ?? -1))
  const available = [...new Set(all.map(item => item.kind))]
  const docker = available.some(k => ['image', 'volume', 'shared_layer'].includes(k))
  const busy = !data && !error
  return <Modal open width={800} title={'占用归因 · ' + server + ' · ' + query.mount}
    onCancel={close} footer={<div className={s.actions}>
      {sources.docker && docker && <PageLink to="servers" newTab params={{ server: query.target.nodeId, tab: 'containers' }} label="容器与镜像用量" />}
      <Button disabled={busy} onClick={() => { change(1); select(''); reload() }}>重新核对</Button>
      <Button onClick={close}>关闭</Button>
    </div>}>
    <div className={s.muted}>
      采样 {new Date(query.sampledAt).toLocaleString()}
      {!!data?.observedAt && ' · 核对 ' + new Date(data.observedAt).toLocaleString()}
    </div>
    {busy && <div className={s.row}><Spin />正在只读核对目录与挂载标识…</div>}
    {error && <Alert type="error" showIcon title={error} description="若采样已过期或目录授权发生变化，请刷新采样。" />}
    {data && <>
      <div className={s.row}>
        <strong>已用 {bytes(data.usedBytes)}</strong>
        <strong>已归因 {bytes(data.attributedBytes)}</strong>
        <strong>未归因 {bytes(data.unattributedBytes)}</strong>
        {data.status !== 'ready' && <Tag color="orange">{data.status === 'unknown' ? '无法核实' : '部分可核实'}</Tag>}
      </div>
      <div className={s.muted}>仅统计本挂载点上有权查看的目录分配块，硬链接和共享层只计一次。未归因包含其他数据与无法测量的部分。占用量不代表可回收空间。</div>
      {data.notes.map(note => <div key={note} className={s.problem}>{notes[note]}</div>)}
      {!!all.length && <div className={s.actions}>
        <Select aria-label="占用类型" value={kind} style={{ width: 180 }} onChange={value => { select(value); change(1) }}
          options={['', ...available].map(value => ({ value, label: kinds[value] ?? '全部类型' }))} />
        <span>{rows.length} 项</span>
      </div>}
      {!rows.length && !data.notes.length && <div className={s.muted}>该挂载点未匹配到可见目录。</div>}
      {rows.slice((page - 1) * 6, page * 6).map((item, i) =>
        <div key={i} className={s.row}>
          <div className={s.grow}>
            <div>
              <Tag>{kinds[item.kind]}</Tag>
              <strong title={item.name}>{[item.project, item.service, compact(item.name)].filter(Boolean).join(' · ')}</strong>
              {item.referenced && <Tag color="blue">{item.projectId ? '有部署记录' : '有容器引用'}</Tag>}
            </div>
            {item.deployment && <span className={s.muted}>部署 {item.deployment.slice(0, 12)}{item.kind === 'deployment' && ' · 不含产物副本'}</span>}
            {item.sharedBy && <span title={item.sharedBy.join('、')}>共 {item.sharedBy.length} 个镜像 · {item.sharedBy.slice(0, 3).map(compact).join('、')}{item.sharedBy.length > 3 ? ' 等' : ''}</span>}
            {item.logicalBytes != null && <div className={s.muted}>
              {item.kind === 'artifact' ? '平台原件' : '镜像逻辑大小'} {bytes(item.logicalBytes)} · 不另计
            </div>}
            {item.state !== 'measured' && <div className={s.muted}>{states[item.state]}</div>}
          </div>
          <strong>{item.state === 'shared' ? '已合并' : bytes(item.bytes)}</strong>
          <Related item={item} sources={sources} server={query.target.nodeId} />
        </div>)}
      {rows.length > 6 && <Pagination current={page} pageSize={6} total={rows.length} onChange={change} showSizeChanger={false} />}
    </>}
  </Modal>
}
