import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import type { NodeDetail, NodeImpact } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import type { NodeDirectory } from './useNodeDirectory'
import s from '../../patterns/Fields.module.css'

export function References({ impact, retiring }: { impact: NodeImpact; retiring: boolean }) {
  if (!impact.referenced || !impact.current) return retiring ?
    <span>没有阻止退役的分组或资源引用。删除将停用节点并移除当前端点，历史修订保留。</span> : null
  return <>
    <Alert type="warning" title="有分组或其他模块正在引用此节点" showIcon
      description={retiring ? '请先移出分组、解除引用，再重试删除。不可见的引用需由对应管理员处理。' :
        '修改后需重新冻结相关目标，已完成的操作记录保留。'} />
    {impact.groups?.map(g => <div className={s.row} key={g.id}>
      <div className={s.grow}>{g.name} · 修订 {g.revision} · 可见的当前快照 {g.snapshots} 份</div>
      <PageLink to="node-groups" params={{ group: g.id }} label="管理分组" />
    </div>)}
    {impact.catalogReference && <div className={s.actions}>
      <span>存在资源引用，请在来源资源中解除关联。</span>
      <PageLink to="catalog" params={{ resource: impact.current.id }} label="查看关联资源" />
    </div>}
  </>
}

export default function NodeRelations({ client, node, directory, catalog }: {
  client: Client; node: NodeDetail; directory: NodeDirectory; catalog: boolean
}) {
  const history = useQuery(client, 'nodeHistory', { id: node.id }, true, String(node.revision))
  const groups = directory.memberships.get(node.id) ?? []
  return <>
    {directory.groups.error && <Alert type="warning" title={directory.groups.error}
      action={<Button onClick={() => void directory.groups.reload()}>重新读取分组</Button>} />}
    {(directory.groups.data || catalog) && <section aria-label="所属分组与资源" className={s.stack}>
      {directory.groups.data && <div className={s.actions}>
        <strong>所属分组</strong>
        {groups.length ? groups.map(g => <PageLink key={g.id} to="node-groups" params={{ group: g.id }} label={g.name} />) :
          <span className={s.muted}>不在当前可见分组中</span>}
      </div>}
      {catalog && <div><PageLink to="catalog" params={{ resource: node.id }} label="查看关联资源" /></div>}
    </section>}
    <details>
      <summary>节点变更记录（最近 30 次）</summary>
      {history.error && <Alert type="error" title={history.error} action={<Button onClick={history.reload}>重试</Button>} />}
      {history.data?.map(r => <div key={r.revision} className={s.row}>
        <strong>{r.revision === 1 ? '登记' : '更新'} · 修订 {r.revision}</strong>
        <span>版本 {r.version} · {r.endpoints} 个端点</span>
        <time>{new Date(r.changedAt).toLocaleString('zh-CN')}</time>
      </div>)}
    </details>
  </>
}
