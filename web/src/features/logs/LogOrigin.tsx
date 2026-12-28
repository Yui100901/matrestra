import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { LoadState } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import { RunCard } from './RunTarget'
import s from '../../patterns/Fields.module.css'

// A URL can narrow a list, but cannot prove that the viewer can register
// a source. Check the exact visible target even when no sources exist yet.
export function useLogOrigin({ client, account }: Pick<Context, 'client' | 'account'>,
  preset: { kind: string; target: string } | undefined, revision: number) {
  const task = preset?.kind === 'task'
  const service = preset?.kind === 'service'
  const id = preset?.target ?? ''
  const permitted = has(account, task ? 'engine.read' : 'services.read')
  const scope = id + ':' + revision
  const runs = useQuery(client, 'graphTasks', { before: 0, id: '', state: '', runId: id }, task && permitted, scope)
  const services = useQuery(client, 'serviceList', undefined, service && permitted, scope)
  if (!task && !service) return
  const query = task ? runs : services
  const run = runs.data?.items.find(row => row.id === id)
  const match = services.data?.items.find(row => row.id === id)
  const item = run ?? match
  const label = task ? '运行' : '服务'
  const message = '未找到可见' + label + '，请核对链接或申请相应读取权限。'
  const summary = !permitted || query.denied ? <NextStep kind="readonly" message={message} /> :
    query.error ? <NextStep kind="error" message={label + '信息读取失败。' + query.error} retry={query.reload} /> :
    !query.data ? <LoadState state="loading" /> :
    run ? <RunCard run={run} /> :
    match ? <div role="group" aria-label="目标服务" className={s.note}>
      <div className={s.actions}>
        <strong>{match.name}</strong>
        <CopyableID value={match.id} label="复制服务编号" />
        <PageLink to="services" params={{ service: match.id }} label="查看原服务" newTab />
      </div>
    </div> : <NextStep kind="readonly" message={message} />
  return {
    summary, item, action: task ? '按本次运行登记' : '为当前服务登记日志源',
    name: item && [...item.name].slice(0, 66).join('') + ' · ' + id.slice(-8),
  }
}
