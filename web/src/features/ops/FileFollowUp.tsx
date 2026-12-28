import { useState } from 'react'
import { Button, Checkbox } from 'antd'
import type { OpsDetail } from '../../api/generated'
import { fileExclusions } from './fileChanges'
import s from '../../patterns/Fields.module.css'

type Props = {
  data: OpsDetail
  disabled: boolean
  canWrite: boolean
  canCommand: boolean
  open: (mode: 'retry' | 'reload', nodes: string[]) => void
}

export default function FileFollowUp({ data, disabled, canWrite, canCommand, open }: Props) {
  const [selected, select] = useState<string[]>([])
  const rows = data.results.map(v => {
    const name = data.targets.find(t => t.node === v.node)?.name ?? v.node
    const action = data.fileActions?.find(a => a.node === v.node)
    const mode = action?.mode
    const permission = canWrite && (mode !== 'reload' || canCommand)
    const reason = action?.reason || (!permission ? 'permission' : mode === 'retry' || mode === 'reload' ? '' : 'receipt')
    return { node: v.node, name, mode, reason }
  })
  const picked = (mode: string) => rows.filter(v => !v.reason && v.mode === mode && selected.includes(v.node)).map(v => v.node)
  const retry = picked('retry'), reload = picked('reload')
  return <section className={s.note} aria-label="配置分发处置">
    <div className={s.stack}>
      <strong>配置分发处置 · {data.definition.path}</strong>
      {data.definition.validation && <div className={s.muted}>原任务校验格式 · {data.definition.validation}</div>}
      <div className={s.muted}>失败或冲突的服务器可以重新核对文件。仅已确认发生变更的服务器可以准备重载，两项操作都要单独预检和确认。</div>
      {rows.map(row => <div key={row.node} className={s.row}>
        <div className={s.grow}>
          {row.reason ? <strong>{row.name}</strong> :
            <Checkbox disabled={disabled} checked={selected.includes(row.node)}
              aria-label={(row.mode === 'retry' ? '重新预览 ' : '准备重载 ') + row.name}
              onChange={e => select(e.target.checked ? [...selected, row.node] : selected.filter(id => id !== row.node))}>{row.name}</Checkbox>}
          <span className={s.muted}> · {row.node.slice(0, 8)}</span>
        </div>
        {row.reason ? <span className={s.muted}>已排除 · {fileExclusions[row.reason] || '请重新核对回执'}</span> :
          <span>{row.mode === 'retry' ? '可重新预览' : '可准备重载'}</span>}
      </div>)}
      <div className={s.actions}>
        {canWrite && <Button disabled={disabled || !retry.length} onClick={() => open('retry', retry)}>重新预览失败机（{retry.length}）</Button>}
        {canWrite && canCommand && <Button disabled={disabled || !reload.length} onClick={() => open('reload', reload)}>准备重载命令（{reload.length}）</Button>}
      </div>
    </div>
  </section>
}
