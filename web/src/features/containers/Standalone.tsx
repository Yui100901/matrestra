import { useLayoutEffect, useRef, useState } from 'react'
import { Alert, Button, Dropdown, Input, Modal } from 'antd'
import type { ContainerInventory, ContainerItem } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { Code, kind, sameHost, status, target } from './Common'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; inventory: ContainerInventory; item: ContainerItem; review: (id: string) => void }
type Change = 'rename' | 'remove_container'

// Use the authorized inventory, including peers hidden by the table filter.
// Count a container at most once per volume even if it has several mounts.
function MountReview({ item, containers }: { item: ContainerItem; containers: ContainerItem[] }) {
  const names = new Set(item.mounts.filter(m => m.type === 'volume' && m.name).map(m => m.name))
  const other = item.mounts.filter(m => m.type !== 'volume' || !m.name).length
  return <section className={s.note} aria-label="挂载与外部依赖">
    <strong>当前清单 · {names.size} 个命名卷</strong>
    {Array.from(names, name => {
      const peers = containers.filter(v => v.id !== item.id && v.mounts.some(m => m.type === 'volume' && m.name === name))
      const writers = peers.filter(v => v.mounts.some(m => m.type === 'volume' && m.name === name && m.access === 'rw'))
      return <div key={name} className={s.row}>
        <span className={s.grow}>{name}</span>
        <span>{peers.length ? '另有 ' + peers.length + ' 个容器挂载，已知可写 ' + writers.length + ' 个' : '未见其他容器挂载'}</span>
      </div>
    })}
    {other > 0 && <div>另有 {other} 处挂载无法按卷名核对，请检查宿主目录。</div>}
    <div className={s.muted}>请另行核对外部脚本、DNS 和监控配置。清单无法识别全部外部依赖。</div>
  </section>
}

export default function Standalone({ client, inventory, item, review }: Props) {
  const { host } = inventory
  const [action, select] = useState<Change>()
  const [name, edit] = useState('')
  const { run, busy, error, clear } = useAction()
  const [stale, changed] = useState(false)
  const request = useRef<AbortController | null>(null)
  useLayoutEffect(() => () => request.current?.abort(), [client, host, item])
  if (host.projectId || !host.targetId.startsWith('server.') || host.disabledControl || host.disabledImages) return null
  const blocked = !item.standalone || !!item.config?.project || item.autoRemove || !['exited', 'running', 'created'].includes(item.state)
  if (blocked) return <span className={s.muted} title="已托管、存在引用、操作未结束或无法核实独立性">不允许改名或删除</span>
  const stopped = item.state === 'exited'
  const rename = action === 'rename'
  const valid = /^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,119}$/.test(name) && !/^[a-f0-9]{64}$/.test(name) &&
    !name.toLowerCase().startsWith('matrestra-') && name !== item.name
  const canPreview = rename ? valid : stopped
  function open(key: Change) {
    edit('')
    clear()
    changed(false)
    select(key)
  }
  function preview() {
    if (!action || stale || !canPreview) return
    void run(async () => {
      const job = new AbortController()
      request.current = job
      const result = await client.call('containerPreview', {
        target: target(host), kind: action, containerId: item.id, name: rename ? name : '', packageId: '',
        reason: rename ? '重命名独立容器' : '删除已停止的独立容器，保留镜像和卷',
      }, undefined, job.signal)
      if (job.signal.aborted || client.signal.aborted) return
      if (!sameHost(host, result.host) || result.kind !== action || result.state !== 'preview' ||
        result.containerId !== item.id || result.image !== item.image || result.beforeState !== item.state ||
        (rename ? result.originName !== item.name || result.name !== name : result.name !== item.name)) {
        changed(true)
        return
      }
      review(result.id)
    })
  }
  return <>
    <Dropdown trigger={['click']} menu={{ items: [
      { key: 'rename', label: kind.rename },
      { key: 'remove_container', label: kind.remove_container, danger: true, disabled: !stopped },
    ], onClick: ({ key }) => open(key as Change) }}>
      <Button disabled={busy} aria-label={'更多操作 · ' + item.name}>更多操作</Button>
    </Dropdown>
    {action && <Modal open title={kind[action] + ' · ' + item.name} okText="预览操作" cancelText="取消"
      confirmLoading={busy} onOk={preview} onCancel={() => { if (!busy) select(undefined) }}
      okButtonProps={{ disabled: !canPreview || stale, danger: !rename }}>
      <div className={s.stack}>
        <div>{host.name} · {status[item.state]} · {item.name}</div>
        <Code label="容器" value={item.id} />
        {rename ? <>
          <label className={s.field}>新容器名
            <Input disabled={busy || stale} aria-label="新容器名" value={name} maxLength={120} onChange={e => edit(e.target.value)} />
          </label>
          <span className={s.muted}>以字母或数字开头，允许点、下划线和短横线，共 2 至 120 位。请避开原名、完整容器编号和 matrestra- 前缀。</span>
          <Alert type="warning" title="原名称会失效。请先确认外部程序没有按原名连接。" />
        </> : <Alert type="warning" title="确认执行后，容器可写层将永久丢失。镜像和卷会保留，不会强制停止容器。" />}
        <MountReview item={item} containers={inventory.containers} />
        <span>下一步将核对服务器、实例和占用情况。预览不会修改容器。</span>
        {(stale || error) && <Alert type="error" title="无法核对独立容器，请刷新清单并检查名称、引用和当前权限。" />}
      </div>
    </Modal>}
  </>
}
