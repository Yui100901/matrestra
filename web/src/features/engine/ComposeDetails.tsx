import type { Client } from '../../api/client'
import type { ComposeManifest, GraphNode } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { validDigest } from './composePlan'
import s from '../../patterns/Fields.module.css'

export function ComposeDetails({ value }: { value: ComposeManifest }) {
  return <div className={s.stack}>
    <strong>服务栈 · {value.name} · {value.services.length} 个服务</strong>
    {value.services.map((v, i) => <div key={v.name} className={s.note}>
      <strong>{i + 1}. {v.name} → {v.container || value.name + '-' + v.name + '-1'}</strong>
      <div>{v.networkMode === 'none' ? '禁用网络' : '栈内桥接'} · {v.readOnly ? '只读根目录' : '可写根目录'}</div>
      {!!v.depends?.length && <div>等待 {v.depends.map(d => d.name + (d.healthy ? ' 健康' : ' 启动')).join('、')}</div>}
      {!!v.ports?.length && <div>端口 · {v.ports.map(p => p.startsWith('0.0.0.0:') ?
        <strong key={p} className={s.problem}>所有网卡 {p} </strong> : <span key={p}>{p} </span>)}</div>}
      {!!v.volumes?.length && <div>命名卷 · {v.volumes.join('、')}</div>}
      {!!v.environment?.length && <div>变量 · {v.environment.map(e => e.name === e.variable ? e.name : e.name + ' ← ' + e.variable).join('、')}</div>}
    </div>)}
  </div>
}

export function useStackDefinition(client: Client, node: GraphNode, projectId?: string) {
  const literal = (key: string) => node.inputs?.find(v => v.name === key)?.value ?? ''
  const id = literal('definition')
  const enabled = !!projectId && node.type === 'containers.compose' && projectId === literal('project') && validDigest(id)
  return useQuery(client, 'composeManifest', { id, projectId: projectId ?? '' }, enabled)
}

export function StackReview({ client, node, projectId }: { client: Client; node: GraphNode; projectId: string }) {
  const { data, error } = useStackDefinition(client, node, projectId)
  if (!data) return <div role="status">{error || '正在读取固定清单…'}</div>
  return <ComposeDetails value={data} />
}
