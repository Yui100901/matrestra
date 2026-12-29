import type { Account, SceneOperation } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { sources, type Data } from './common'
import { graphProjectionIssue } from './projection'

export function useFlow({ client, catalog }: Data, account: Account, operation: SceneOperation | null) {
  const { links } = useNavigation()
  const o = operation?.kind === 'flow' ? operation : undefined
  const engine = links.find(link => link.id === 'engine')
  const readable = !!o && catalog.flows && !!engine && account.scoped.includes('engine.read')
  const selected = !!o?.graphId && o.graphVersion > 0
  const graphs = useQuery(client, 'graphList', undefined, readable)
  const graph = useQuery(client, 'graphVersion', { id: o?.graphId ?? '', version: o?.graphVersion ?? 0 }, readable && selected)
  const versions = graphs.data?.filter(g => g.latest > 0) ?? []
  const nodes = graph.data?.plan.draft.nodes ?? []
  const entries = nodes.filter(n => o && n.type === 'engine.start' && n.sources?.includes(o.source))
  const entry = entries.find(n => n.id === o?.entry)
  const ends = nodes.filter(n => n.type === 'engine.end')
  const prepare = readable && account.scoped.includes('engine.publish') &&
    (account.permissions.includes('engine.create') || account.scoped.includes('engine.edit')) ? engine.href : undefined
  const loading = readable && !graphs.data && !graphs.error
  const pending = readable && selected && !graph.data && !graph.error
  const failure = graphs.error || graph.error
  const issue = !o ? '' :
    !catalog.flows ? '当前安装未提供执行图。' :
    !readable || graphs.denied || graph.denied ? '无法读取执行图，请核对执行图模块和读取权限。' :
    failure ? '读取流程失败。' + failure :
    loading ? '正在读取可选流程…' :
    !versions.length ? graphs.data?.length ? '当前可见的执行图都还没有发布版本。' : '当前没有可选的已发布流程。' :
    selected && !versions.some(g => g.id === o.graphId && g.latest >= o.graphVersion) ? '所选流程版本已不可用，请重新选择。' :
    pending ? '正在读取流程版本…' :
    graph.data && !entries.length ? '此版本没有匹配调用来源的入口。' :
    graph.data && o.entry && !entry ? '原入口已不可用，请重新选择。' :
    entry ? graphProjectionIssue(o, entry, ends) : ''
  const guide = o && readable && !loading && !pending && !failure && (!versions.length || selected && !entries.length)
    ? '请先发布执行图，让开始节点允许「' + sources[o.source] + '」调用。返回后再选择流程、版本和入口。' : ''
  return { versions, entries, ends, issue, loading, pending, guide, reloadVersion: graph.reload,
    retry: failure ? () => { graphs.reload(); graph.reload() } : undefined, prepare }
}
