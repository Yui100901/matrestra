import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { ContainerHost, ContainerItem, ContainerOperation } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { useDraft } from '../../patterns/useDraft'
import { Panel } from '../../ui'
import { Code, HostFacts, Hosts, Mounts, target } from './Common'
import s from '../../patterns/Fields.module.css'

export type Plan = { kind: 'capture', source: ContainerHost, item: ContainerItem } |
  { kind: 'restore', source: ContainerHost, item: ContainerOperation }

export default function Transfer({ client, plan, hosts, back, open }: {
  client: Client, plan: Plan, hosts: ContainerHost[], back: () => void, open: (id: string) => void
}) {
  const [destination, choose] = useState('')
  const [name, rename] = useState('')
  const [note, edit] = useState('')
  const [busy, pending] = useState(false)
  const [error, fail] = useState('')
  useDraft(!!name || !!note)
  const { source, item } = plan
  const options = hosts.filter(h => !h.disabledTransfer && h.engine !== source.engine && h.platform === source.platform &&
    (source.stage !== 'production' || h.stage === 'production'))
  const host = plan.kind === 'capture' ? source : options.find(h => h.targetId === destination)
  const ok = plan.kind === 'capture' || /^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,119}$/.test(name) && !/^[a-f0-9]{64}$/.test(name)
  async function preview() {
    if (!host || busy || !ok || !note.trim()) return
    pending(true)
    fail('')
    try {
      const result = await client.call('containerPreview', {
        target: target(host), kind: plan.kind, reason: note.trim(), name,
        containerId: plan.kind === 'capture' ? item.id : '', packageId: plan.kind === 'restore' ? plan.item.packageId : '',
      })
      open(result.id)
    } catch (e) { fail(reason(e)) }
    finally { pending(false) }
  }

  return <Panel title={plan.kind === 'capture' ? '打包前检查' : '选择隔离恢复目标'}>
    <div className={s.stack}>
      <strong>来源 · {source.name} / {item.name}</strong>
      <Code label="镜像摘要" value={item.image} />
      <Mounts items={item.mounts} />
      {plan.kind === 'capture'
        ? <Alert type="warning" title="预览不会停止容器" description="执行打包会停写并重新查询所有写入者。请先排空请求、确认应用已落盘并安排恢复服务。源容器将保持停止。" />
        : <>
          <Code label="应用包" value={plan.item.packageId} />
          <Code label="包摘要" value={plan.item.digest} />
          {options.length ? <Hosts hosts={options} host={host} choose={choose} label="恢复主机" />
            : <Alert type="warning" title="没有符合条件的隔离目标" description="请选择同项目和同平台的另一台主机。生产包只能恢复到生产主机。" />}
          <label className={s.field}>新容器名称
            <Input aria-label="新容器名称" placeholder="2 至 120 个字符，以字母或数字开头" value={name} maxLength={120}
              status={name && !ok ? 'error' : undefined} onChange={e => rename(e.target.value)} />
          </label>
          <span className={s.muted}>仅使用字母、数字、点、下划线和短横线。已有容器和卷不会被覆盖。</span>
        </>}
      {host && <HostFacts host={host} />}
      {host?.stage === 'production' && <Alert type="warning" title="将影响生产主机，执行前请核对停写窗口和恢复安排。" />}
      <label className={s.field}>操作理由与恢复安排
        <Input.TextArea aria-label="操作理由与恢复安排" rows={3} maxLength={500} value={note}
          placeholder="说明停写窗口、核验方式和异常处置。请勿填写敏感信息。" onChange={e => edit(e.target.value)} />
      </label>
      {error && <Alert type="error" title={error} description={plan.kind === 'capture'
        ? '请刷新清单，检查其他写入者、根目录只读、隔离设置、本地命名卷和健康检查。'
        : '请核对应用包完整性、目标权限、主机身份和名称冲突。'} />}
      <div className={s.actions}>
        <Button type="primary" disabled={!host || !ok || !note.trim()} loading={busy} onClick={preview}>预览影响</Button>
        <Button disabled={busy} onClick={back}>取消预览</Button>
      </div>
    </div>
  </Panel>
}
