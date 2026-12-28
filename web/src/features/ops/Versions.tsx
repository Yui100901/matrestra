import { useState } from 'react'
import { Button } from 'antd'
import type { Client } from '../../api/client'
import type { Node, OpsDefinition } from '../../api/generated'
import NextStep from '../../patterns/NextStep'
import { useQuery } from '../../patterns/useQuery'
import { Panel } from '../../ui'
import { actions } from './Definition'
import Order from './Order'
import { timingLabel } from './Timing'
import s from '../../patterns/Fields.module.css'

export function manualCopy(d: OpsDefinition, suffix: string): OpsDefinition {
  return { ...d, id: '', revision: 0, name: Array.from(d.name).slice(0, 36).join('') + suffix,
    segment: d.segment && { ...d.segment, roundId: undefined },
    cron: '', zone: '', missed: '' }
}

type Props = {
  client: Client; current: OpsDefinition; nodes: Node[]; kinds: string[]
  edit?: (value: OpsDefinition) => void
}

export default function Versions({ client, current, nodes, kinds, edit }: Props) {
  const [cursors, page] = useState<number[]>([])
  const [revision, choose] = useState(0)
  const id = current.id
  const history = useQuery(client, 'opsVersions', { id, revision: cursors.at(-1) ?? 0 })
  const selected = history.data?.items.find(v => v.id === id && v.revision === revision)
  const version = useQuery(client, 'opsVersion', { id, revision }, !!selected)
  const d = version.data?.id === id && version.data.revision === revision ? version.data : undefined
  const last = history.data?.items.at(-1)
  function turn(next: number[]) {
    choose(0)
    page(next)
  }
  return <Panel title="方案版本">
    {history.error && <NextStep kind="error" message={history.error} retry={history.reload} />}
    {history.data?.items.map(v => <div key={v.revision} className={s.row}>
      <div className={s.grow}>
        <strong>修订 {v.revision} · {v.name}</strong>{v.revision === current.revision && '（当前）'}
        <div className={s.muted}>{actions[v.kind]} · {v.targets} 台 · {v.scheduled ? '定时' : '手动'}
          {v.createdAt ? ' · ' + new Date(v.createdAt).toLocaleString() : ' · 升级时保留'}</div>
      </div>
      <Button onClick={() => choose(v.revision === revision ? 0 : v.revision)}>
        {v.revision === revision ? '收起修订 ' : '查看修订 '}{v.revision}
      </Button>
    </div>)}
    {(!!cursors.length || history.data?.more) && <div className={s.actions}>
      <Button disabled={!cursors.length} onClick={() => turn(cursors.slice(0, -1))}>上一页版本</Button>
      <span>第 {cursors.length + 1} 页</span>
      <Button disabled={!history.data?.more || !last} onClick={() => last && turn([...cursors, last.revision])}>下一页版本</Button>
    </div>}
    {version.error && <NextStep kind="error" message={version.error} retry={version.reload} />}
    {d && <section aria-label="版本详情" className={s.stack}>
      <strong>修订 {d.revision} · {d.name}</strong>
      {d.preset && <span>参数组 {d.preset}</span>}
      {d.cron && <span>原计划 {timingLabel(d.cron)} · {d.zone} · {d.missed === 'once' ? '合并补跑一次' : '记录并跳过'}</span>}
      {d.baseline && <span className={s.code}>基线 SHA-256　{d.baseline}</span>}
      {d.validation && <span>写入前检查 {d.validation} 语法</span>}
      {d.kind === 'write' && <pre className={s.wrap}>{d.content || '空文件'}</pre>}
      <Order definition={d} nodes={nodes} />
      {edit && kinds.includes(d.kind) && <>
        <span className={s.muted}>复用只会打开手动草稿。原有分组快照会保留，保存或执行前将重新检查全部目标。</span>
        <div className={s.actions}>
          <Button onClick={() => edit(manualCopy(d, ' 副本'))}>复制此版为新方案</Button>
          {d.revision < current.revision && <Button onClick={() => edit({ ...d, revision: current.revision,
            cron: '', zone: '', missed: '' })}>以此版编辑当前方案</Button>}
        </div>
      </>}
    </section>}
  </Panel>
}
