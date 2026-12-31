import { AgentStatus } from './NodeAgent'
import { Button, Checkbox } from 'antd'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Access, addresses, ConnectionActions, type ServerItem, Usage } from './ServerCard'
import css from './Servers.module.css'

export default function ServerTable({ rows, ssh, metrics }: { rows: ServerItem[]; ssh: boolean; metrics: boolean }) {
  const { navigate } = useNavigation()
  return <div className={css.list}>
    <table aria-label="服务器清单">
      <thead><tr>
        <th scope="col">服务器 / 分组</th>
        <th scope="col">{ssh ? 'SSH 用户与地址' : '地址'}</th>
        {ssh && <th scope="col">接入状态 / 最近测试</th>}
        {metrics && <th scope="col">资源 / 最近采样</th>}
        <th scope="col">操作</th>
      </tr></thead>
      <tbody>{rows.map(item => {
        const { server, status, groups, selectable, selected, toggle, operate, manage, edit } = item
        const tags = [...groups.map(g => g.name), ...server.profile.tags]
        return <tr key={server.id} data-selected={selected} data-list-row={server.id}>
          <td>
            <div className={css.title}>
              {selectable && <Checkbox aria-label={'选择 ' + server.name} checked={selected} onChange={e => toggle(e.target.checked)} />}
              <button className={css.name} onClick={() => navigate('/console/servers?' + new URLSearchParams({ server: server.id }))}>{server.name}</button>
            </div>
            {item.agent && <AgentStatus device={item.agent} now={item.now} />}
            {!!tags.length && <span className={css.info} title={tags.join(' · ')}>{tags.slice(0, 2).join(' · ')}{tags.length > 2 && ' 等 ' + tags.length + ' 项'}</span>}
          </td>
          <td className={css.endpoint}>{status?.login && <div>{status.login}</div>}{status?.address ?? (addresses(server) || '未登记地址')}</td>
          {ssh && <td>
            {status ? <Access status={status} /> : '暂无接入信息'}
            <span className={css.info}>{status?.probedAt ? new Date(status.probedAt).toLocaleString('zh-CN') : '—'}</span>
          </td>}
          {metrics && <td>
            {status?.usage ? <Usage usage={status.usage} /> : '暂无读数'}
            {!!status?.collection?.sampledAt && <span className={css.info}>
              {new Date(status.collection.sampledAt).toLocaleString('zh-CN')}
              {!!status.collection.expiresAt && status.collection.expiresAt < Date.now() && ' · 已过期'}
            </span>}
          </td>}
          <td><div className={css.actions}>
            <ConnectionActions {...item} />
            {status?.monitor && <PageLink to="servers" params={{ server: server.id, tab: 'metrics' }} label="趋势" />}
            {operate && status?.state === 'trusted' && <PageLink to="ops" params={{ nodes: server.id, kind:'command' }} label="运行命令" />}
            {manage && <Button type="text" onClick={edit}>编辑</Button>}
            {!manage && !status && <PageLink to="servers" params={{ server: server.id }} label="查看详情" />}
          </div></td>
        </tr>
      })}</tbody>
    </table>
  </div>
}
