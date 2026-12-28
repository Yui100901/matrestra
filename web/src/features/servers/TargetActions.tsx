import { Button } from 'antd'
import type { Account, NodeGroup } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { has } from '../inventory/labels'

export type Tools = {
  account: Account
  operate: boolean
  inspect: boolean
  test?: (ids: string[], group?: NodeGroup) => void
  ready: (id: string) => boolean
}

export function TargetActions({ tools, group, ids, command = '群体控制' }: {
  tools: Tools; group?: NodeGroup; ids: string[]; command?: string
}) {
  const { account, operate, inspect, test, ready } = tools
  if (!ids.length) return null
  const withinLimit = ids.length <= 32
  const params: Record<string, string> = group ? { group: group.id } : { nodes: ids.join(',') }
  const control = operate && (group ? has(account, 'nodes.groups') && has(account, 'nodes.manage') : withinLimit)
  const source = group ? { ...params, groupRevision: String(group.revision) } : params
  return <>
    {test && withinLimit && <Button disabled={!ids.some(ready)} onClick={() => test(ids, group)}>
      {group ? '测试整组连接' : '测试所选连接'}
    </Button>}
    {inspect && withinLimit && <>
      <PageLink to="servers" params={{ ...params, view:'compare' }} label={group ? '分组巡检' : '对比所选'} />
      {has(account, 'ssh.manage') && <PageLink to="servers" params={{ ...params, view:'maintenance' }} label="安排维护" />}
    </>}
    {control && <>
      {has(account, 'ops.command') && <PageLink to="ops" label={command} params={{ ...source, kind:'command' }} />}
      {has(account, 'ops.file_read') && <PageLink to="ops" label="批量读取文件" params={{ ...source, kind:'read' }} />}
      {has(account, 'ops.file_write') && <PageLink to="ops" label="分发文件" params={{ ...source, kind:'write' }} />}
    </>}
    {operate && withinLimit && <PageLink to="ops" label="保存为常用目标" params={{ view:'targets', nodes:ids.join(',') }} />}
  </>
}
