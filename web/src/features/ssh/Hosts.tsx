import { useState } from 'react'
import { Input } from 'antd'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { states } from './Progress'
import CollectionStatus from '../inventory/CollectionStatus'
import NextStep from '../../patterns/NextStep'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import s from '../../patterns/Fields.module.css'

export default function Hosts({ account, client }: Context) {
  const readable = has(account, 'nodes.read')
  const nodes = useRead(client, 'nodeList', readable)
  const access = useRead(client, 'sshStatuses', readable)
  const { memory } = useNavigation()
  const [query, search] = useState(memory.filters?.keyword ?? '')
  const visible = new Map(access.data?.map(v => [v.nodeId, v]))
  useListPosition(memory, !!nodes.data && !!access.data, { keyword: query })
  const servers = nodes.data?.filter(n => n.kind === 'server' && visible.has(n.id))
  const rows = servers?.filter(n => (n.name + ' ' + n.id).toLowerCase().includes(query.trim().toLowerCase()))
  const create = has(account, 'nodes.create')
  const manage = has(account, 'ssh.manage')
  const error = nodes.error || access.error
  return <div className={s.stack}>
    <PageHeader title="SSH 主机连接" description="只列出同时具有节点读取与 SSH 查看权限的服务器。在服务器详情续办接入。"
      actions={create && <PageLink to="nodes" params={{ register: 'server' }} label="登记服务器" />} />
    <details open={servers?.length === 0}><summary>接入服务器</summary>
      <ol>
        <li>选择内置服务器类型直接登记，也可选用自定义类型。</li>
        <li>在节点中添加 SSH 端点，填入主机地址和端口。</li>
        <li>在凭据管理为此端点分配连接引用，在节点详情绑定用户和凭据版本。</li>
        <li>观测主机指纹，通过独立可信渠道核对完整指纹，再核验并进行只读连通测试。</li>
      </ol>
      <div className={s.actions}>
        {has(account, 'nodes.define') && <PageLink to="node-types" params={{ kind: 'server' }} label="创建自定义服务器类型" />}
        {manage && <PageLink to="vault" label="分配连接引用" />}
      </div>
      {!manage && <span className={s.muted}>如需配置接入，请向管理员申请相应服务器的 SSH 配置权限。</span>}
    </details>
    {!readable ? <NextStep kind="readonly" message="请申请目标服务器的节点读取权限。" /> :
      error ? <NextStep kind="error" message={error} retry={() => { nodes.reload(); access.reload() }} /> :
        !servers || !access.data ? <LoadState state="loading" /> : !servers.length ?
          <NextStep kind={create ? 'required' : 'readonly'} message={create ? '当前没有可见服务器。请先登记服务器节点，核对节点与 SSH 授权。' :
            '请联系管理员登记服务器，并分配节点和 SSH 的查看权限。'} /> :
          <Panel title={'可见服务器 · ' + servers.length}>
            <Input aria-label="搜索服务器" allowClear placeholder="名称或节点编号" value={query} onChange={e => search(e.target.value)} />
            {!rows?.length && <NextStep kind="filtered" clear={() => search('')} />}
            {rows?.map(n => {
              const b = visible.get(n.id)
              return <div key={n.id} className={s.row} data-list-row={n.id}>
                <div className={s.grow}><strong>{n.name}</strong> · 修订 {n.revision}<div className={s.code}>{n.id}</div>
                  {b && b.nodeRevision === n.revision && <span className={s.muted}>
                    {states[b.probeStatus || b.state]}{!!b.probedAt && ' · ' + new Date(b.probedAt).toLocaleString('zh-CN')}
                  </span>}
                  {b?.nodeRevision === n.revision && b.collection && <CollectionStatus value={b.collection} />}
                </div>
                <PageLink to="nodes" params={{ node: n.id, connect: '1' }} label="前往 SSH 接入" />
              </div>
            })}
          </Panel>}
  </div>
}
