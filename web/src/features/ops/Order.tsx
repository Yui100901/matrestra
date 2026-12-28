import { Button } from 'antd'
import type { Node, OpsDefinition, OpsTarget } from '../../api/generated'
import ServerLink from './ServerLink'
import RelatedLogs from '../../patterns/RelatedLogs'
import CopyableID from '../../patterns/CopyableID'
import { actions } from './Definition'
import { SegmentLabel } from './GroupSegments'
import s from '../../patterns/Fields.module.css'

type Props = {
  definition: OpsDefinition; nodes: Node[]; frozen?: OpsTarget[]
  edit?: (value: OpsDefinition) => void; canReadLogs?: boolean
}

export default function Order({ definition: d, nodes, frozen, edit, canReadLogs }: Props) {
  const names = new Map(nodes.map(n => [n.id, n.name]))
  const snapshots = new Map(frozen?.map(t => [t.node, t]))
  function move(index: number, by: number) {
    const ids = [...d.nodes]
    const target = ids[index]
    if (!target || !ids[index + by]) return
    ids.splice(index, 1)
    ids.splice(index + by, 0, target)
    edit?.({ ...d, nodes: ids })
  }
  let last = 0
  return <div className={s.note} role="group" aria-label={frozen ? '执行时的目标' : '派发顺序'}>
    <strong>{frozen ? '执行时的目标' : '派发顺序'} · {d.nodes.length} 台 · {actions[d.kind]}</strong>
    <SegmentLabel part={d.segment} />
    {(d.command || d.path) && <div className={s.code}>{d.command || d.path}</div>}
    <div>按批次顺序执行，批内最多 4 台并发。批末累计失败达到 {d.threshold} 台或结果未知时暂停。</div>
    {d.batches.map((count, batch) => {
      const first = last
      last += count
      return <div key={batch} className={s.row}>
        <div className={s.grow}>
          <strong>第 {batch + 1} 批 · {count} 台</strong>
          {d.nodes.slice(first, last).map((id, offset) => {
            const index = first + offset
            const snapshot = snapshots.get(id)
            // A historic target uses its recorded name even if the node
            // was renamed or removed. Current grants only control links.
            const name = frozen ? snapshot?.name : names.get(id)
            return <div className={s.row} key={id}>
              <div className={s.grow}>
                {index + 1}. {name ?? '主机'}　<CopyableID value={id} label="复制目标主机编号" />
                {snapshot && <div className={s.muted}>服务器修订 {snapshot.nodeRevision} · 接入修订 {snapshot.bindingRevision} · 凭据版本 {snapshot.credentialVersion}</div>}
              </div>
              {edit ? <>
                <Button aria-label={'上移第 ' + (index + 1) + ' 台'} disabled={!index} onClick={() => move(index, -1)}>上移</Button>
                <Button aria-label={'下移第 ' + (index + 1) + ' 台'} disabled={index + 1 === d.nodes.length} onClick={() => move(index, 1)}>下移</Button>
              </> : <>
                {names.has(id) && <ServerLink id={id} label="查看主机" />}
                {canReadLogs && <RelatedLogs kind="node" id={id} label="主机日志" />}
              </>}
            </div>
          })}
        </div>
      </div>
    })}
  </div>
}
