import type { ReactNode } from 'react'
import { Input, InputNumber, Select, Switch } from 'antd'
import type { Node, OpsCommand, OpsDefinition, OpsPage } from '../../api/generated'
import s from '../../patterns/Fields.module.css'
import { FileCheckResult, FileChecks, LocalFile } from './FileSource'
import Timing, { type useTimingPreview } from './Timing'

export const actions: Record<string, string> = { command: '固定命令', read: '读取文件', write: '写入文件', restart: '重启主机', offline: '下线主机' }
export const point: Record<string, string> = { command: 'ops.command', read: 'ops.file_read', write: 'ops.file_write', restart: 'ops.lifecycle', offline: 'ops.lifecycle' }
export function splitHosts(count: number) {
  const batches = [1]
  for (let remaining = count - 1; remaining > 0; remaining -= 8) batches.push(Math.min(8, remaining))
  return batches
}
export const fresh = (kind = 'command'): OpsDefinition => ({
  id: '', revision: 0, name: '', nodes: [], batches: [1], threshold: 1, kind,
  command: kind === 'command' ? 'uptime' : '', path: '', content: '', baseline: '', cron: '', zone: '', missed: '',
})
type Props = { fileFollowUp?: boolean, preview: ReturnType<typeof useTimingPreview>, catalog?: OpsCommand[], source?: ReactNode, value: OpsDefinition, change: (d: OpsDefinition) => void, nodes: Node[], page: OpsPage, allowed: string[], batch: string, size: (v: string) => void }
export default function Definition({ fileFollowUp, preview, catalog, source, value: d, change, nodes, page, allowed, batch, size }: Props) {
  const command = catalog?.find(v => v.id === d.command)
  const names = catalog?.map(v => v.id) ?? page.commands
  const update = (v: Partial<OpsDefinition>) => change({ ...d, ...v })
  const continuing = !!d.segment?.roundId
  const fixedOperation = fileFollowUp || continuing
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>方案名称<Input value={d.name} maxLength={48} onChange={e => update({ name: e.target.value })} /></label>
      <div className={s.field}>操作类型<Select aria-label="操作类型" disabled={fixedOperation} value={d.kind}
        options={Object.entries(actions).filter(([key]) => allowed.includes(point[key] || '') && (point[key] !== 'ops.lifecycle' || page.lifecycle)).map(([value, label]) => ({ value, label }))}
        onChange={kind => update({ kind, preset: undefined, validation: undefined, path: '', content: '', baseline: '', command: kind === 'command' ? 'uptime' : '', cron: '', zone: '', missed: '' })} /></div>
    </div>
    {source}
    {!d.snapshotId && <div className={s.field}>按批次顺序选择主机<Select aria-label="运维主机" mode="multiple" showSearch={{ optionFilterProp: 'label' }} value={d.nodes}
      options={nodes.filter(v => v.kind === 'server' && !v.retired).map(v => ({ value: v.id, label: v.name + ' · ' + v.id.slice(0, 6) }))}
      onChange={ids => update({ nodes: ids })} /></div>}
    <div className={s.fields}>
      <label className={s.field}>各批数量<Input placeholder="1,2,2" value={batch} onChange={e => size(e.target.value)} /></label>
      <div className={s.field}>暂停阈值<InputNumber aria-label="暂停阈值" min={1} max={32} precision={0} value={d.threshold} onChange={v => update({ threshold: v || 1 })} /></div>
      {d.kind === 'command' && <>
        <div className={s.field}>命令名称<Select aria-label="命令名称" disabled={continuing} value={d.command || undefined} placeholder="请选择授权命令"
          options={names.map(value => ({ value, label: value }))}
          onChange={command => update({ command, preset: undefined })} />
          {command && <span className={s.muted}>{command.description} · 超时 {command.timeoutSeconds} 秒</span>}
          {!!catalog && !names.length && <span className={s.note}>所选服务器没有共同可用的命令。</span>}
        </div>
        {(!!command?.presets.length || !!d.preset) && <div className={s.field}>命令参数<Select aria-label="命令参数" allowClear disabled={continuing}
          value={d.preset} placeholder="默认参数" options={command?.presets.map(v => ({ value: v.id, label: v.label }))}
          onChange={preset => update({ preset })} /></div>}
      </>}
      {['read', 'write'].includes(d.kind) && <>
        <label className={s.field}>相对文件路径<Input placeholder="app/settings.conf" readOnly={fixedOperation} value={d.path} onChange={e => update({ path: e.target.value })} /></label>
        <label className={s.field}>基线 SHA-256<Input placeholder="可选" readOnly={fixedOperation} value={d.baseline} onChange={e => update({ baseline: e.target.value })} /></label>
      </>}
    </div>
    {d.kind === 'write' && <>
      {fixedOperation ? <label className={s.field}>新文件内容<Input.TextArea aria-label="新文件内容" rows={7} readOnly value={d.content} /></label> :
        <LocalFile content={d.content} update={content => update({ content })} />}
      {!fixedOperation && <div className={s.actions}><FileChecks value={d.validation} change={validation => update({ validation: validation || undefined })} /></div>}
      <FileCheckResult value={d.content} format={d.validation} />
    </>}
    {!fixedOperation && allowed.includes('ops.schedule') && point[d.kind] !== 'ops.lifecycle' && <div className={s.actions}>
      启用定时计划<Switch aria-label="启用定时计划" checked={!!d.missed} onChange={on => update(on ? { cron: '0 9 * * *', zone: 'Asia/Shanghai', missed: 'skip' } : { cron: '', zone: '', missed: '' })} />
    </div>}
    {d.missed && <Timing value={d} update={update} preview={preview} />}
    <div className={s.muted}>已选 {d.nodes.length} / 32 台。每批最多 8 台，并发最多 4 台。批末累计失败达到 {d.threshold} 台或结果未知时暂停。生产主机仅允许受控读取。</div>
  </div>
}
