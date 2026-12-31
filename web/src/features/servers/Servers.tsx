import { Suspense, useEffect, useLayoutEffect, useState } from 'react'
import { features } from '@features'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import { AppstoreOutlined, CloseOutlined, PlusOutlined, ReloadOutlined, SearchOutlined, TableOutlined } from '@ant-design/icons'
import type { NodeEndpoint, NodeGroup, Server, SSHStatus } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import { useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import ServerCard, { addresses, sortValue, type ServerItem, type Sort } from './ServerCard'
import ServerTable from './ServerTable'
import { useConnectionTests } from './ConnectionTests'
import { TargetActions, type Tools } from './TargetActions'
import ServerDetail from './ServerDetail'
import ServerEditor from './ServerEditor'
import GroupFilter from '../inventory/GroupFilter'
import { GroupEditor, ServerGroups, type Membership } from './ServerGroups'
import s from '../../patterns/Fields.module.css'
import css from './Servers.module.css'

type Edit = { server?: Server; endpoint?: NodeEndpoint; remove?: boolean }
function keyOf(status?: SSHStatus) {
  if (!status) return 'hidden'
  if (status.state === 'trusted') return status.probeStatus === 'connected' ? 'connected' : status.probeStatus ? 'issue' : 'trusted'
  return ['unconfigured', 'unverified', 'pending'].includes(status.state) ? 'pending' : 'issue'
}

export default function Servers(context: Context) {
  const { account, client } = context
  const { params, replaceQuery, memory, links, navigate } = useNavigation()
  const read = has(account, 'nodes.read')
  const create = has(account, 'nodes.create')
  const seeGroups = read && (has(account, 'nodes.groups') || has(account, 'nodes.approve'))
  const editGroups = seeGroups && has(account, 'nodes.groups') && has(account, 'nodes.manage')
  const seeSSH = read && !!endpoints.sshStatuses && has(account, 'ssh.read')
  const canTest = seeSSH && !!endpoints.sshProbe && has(account, 'ssh.probe') && has(account, 'vault.use')
  const Monitoring = seeSSH && has(account, 'ssh.collect') && features.find(v => v.id === 'servers')?.ServerMonitoring
  const Policy = read && !!endpoints.sshMonitorPolicy && has(account, 'ssh.monitor') && features.find(v => v.id === 'servers')?.ServerMonitoring
  const settings = params.get('view') === 'monitor-policy' && !!Policy
  const MonitorPanel = settings ? Policy : Monitoring
  const compare = params.get('view') === 'compare' && !!Monitoring
  const maintenance = params.get('view') === 'maintenance' && !!Monitoring
  const canOperate = links.some(link => link.id === 'ops')
  const [terminal, showTerminal] = useState<Server[]>()
  const Terminal = canOperate && has(account, 'ops.command') && endpoints.opsDiagnosticPreview &&
    features.find(v => v.id === 'ops')?.serverTerminal
  const catalog = useRead(client, 'serverList', read)
  const seeAgent = read && !!endpoints.deviceList && has(account, 'identity.read') && links.some(l => l.id === 'devices')
  const agents = useRead(client, 'deviceList', seeAgent && !context.interrupted,
    [context.generation, account.revision, context.reconnect].join(':'))
  const [now, tick] = useState(Date.now)
  const reloadAgents = agents.reload
  useEffect(() => {
    if (!seeAgent) return
    const timer = window.setInterval(() => { if (!document.hidden) void reloadAgents() }, 30000)
    return () => window.clearInterval(timer)
  }, [seeAgent, reloadAgents])
  useEffect(() => {
    // Repaint at the first deadline instead of re-rendering the entire
    // inventory every second. The server remains authoritative on refresh.
    let deadline = Infinity
    for (const v of agents.data ?? []) {
      if (v.node.kind !== 'server') continue
      for (const at of [v.expiresAt, v.idleUntil]) if (at > now) deadline = Math.min(deadline, at)
    }
    if (!Number.isFinite(deadline)) return
    const timer = window.setTimeout(() => tick(Date.now()), Math.max(0, deadline - Date.now()))
    return () => window.clearTimeout(timer)
  }, [agents.data, now])
  const devices = new Map(agents.data?.filter(d => d.node.kind === 'server').map(d => [d.node.id, d]))
  function agentFor(server: Server) {
    const device = devices.get(server.id)
    return device?.node.revision === server.revision ? device : undefined
  }
  const ssh = useRead(client, 'sshStatuses', seeSSH)
  const { startTests, results } = useConnectionTests(client, changed => changed ? refresh() : void ssh.reload())
  const teams = useRead(client, 'nodeGroups', seeGroups)
  const capabilities = useRead(client, 'capabilities', read && has(account, 'nodes.manage'))
  const manageable = new Set(capabilities.data?.objects.filter(v => v.module === 'nodes' && v.actions.includes('nodes.manage')).map(v => v.id))
  const groups = teams.data?.filter(v => v.servers) ?? []
  const [edit, open] = useState<Edit | undefined>(() => create && params.get('create') === '1' ? {} : undefined)
  const [savedPage, afterSave] = useState<string>()
  useLayoutEffect(() => {
    if (!savedPage || edit) return
    // Navigate only after the editor has removed its draft guard.
    let active = true
    queueMicrotask(() => {
      if (!active) return
      afterSave(undefined)
      navigate(savedPage, savedPage === '/console/servers')
    })
    return () => { active = false }
  }, [edit, navigate, savedPage])
  const [membership, amend] = useState<Membership>()
  const [picked, select] = useState<string[]>(() => memory.filters?.serverSelection ?? [])
  const [table, switchView] = useState(memory.filters?.kind === 'table')
  const [notice, notify] = useState('')
  const [term, search] = useState(memory.filters?.keyword ?? '')
  const [tags, filterTags] = useState(() => memory.filters?.conditions?.filter(v => v.field === 'tag').map(v => v.value) ?? [])
  const list = catalog.data ?? []
  const tagChoices = [...new Set(list.flatMap(v => v.profile.tags))].sort()
  const status = new Map(ssh.data?.map(v => [v.nodeId, v]))
  const serverId = params.getAll('server').length === 1 ? params.get('server') : ''
  const target = list.find(v => v.id === serverId)
  const detail = params.has('server')
  const inGroups = seeGroups && params.get('view') === 'groups'
  const directory = !inGroups && !compare && !maintenance && !settings
  const reloadStatus = ssh.reload
  useEffect(() => {
    if (!Monitoring || detail || compare || maintenance || settings || inGroups) return
    const timer = window.setInterval(() => { if (!document.hidden) void reloadStatus() }, 30000)
    return () => window.clearInterval(timer)
  }, [Monitoring, detail, compare, maintenance, settings, inGroups, reloadStatus])
  const initial = params.getAll('nodes').length === 1 ? params.get('nodes')!.split(',').filter(Boolean).slice(0, 32) : []
  const groupId = params.get('group')
  const group = groups.find(g => g.id === groupId)
  const access = params.get('access') ?? ''
  const sort = params.get('sort') as Sort || 'name'
  const metric = Monitoring && ['cpu', 'memory', 'disk', 'rootDisk', 'rx', 'tx'].includes(sort) ? sort : undefined
  const lookup = new Map<string, typeof groups>()
  for (const g of groups) for (const m of g.members) {
    const placed = lookup.get(m.id) ?? []
    placed.push(g); lookup.set(m.id, placed)
  }
  const statusOf = (n: Server) => {
    const v = status.get(n.id)
    return v && v.nodeRevision === n.revision ? v : undefined
  }
  const keyword = term.trim().toLocaleLowerCase()
  const ungrouped = groupId === 'none' && seeGroups && !!teams.data
  const matches = list.filter(v => (!groupId || (ungrouped ? !lookup.has(v.id) : lookup.get(v.id)?.some(g => g.id === groupId))) &&
    tags.every(tag => v.profile.tags.includes(tag)) &&
    (!access || keyOf(statusOf(v)) === access) &&
    [v.name, v.id, addresses(v), statusOf(v)?.login, v.profile.description, ...v.profile.tags].join(' ').toLocaleLowerCase().includes(keyword))
  if (metric) matches.sort((a, b) => sortValue(statusOf(b), metric) - sortValue(statusOf(a), metric))
  useListPosition(memory, !detail && !compare && !maintenance && !settings && !!catalog.data, { keyword: term, serverSelection: picked, kind: table ? 'table' : 'cards',
    conditions: tags.map(value => ({ field: 'tag', value })) })
  const checked = new Set(picked)
  const canGroup = editGroups && picked.every(id => manageable.has(id))
  const allOn = !!matches.length && matches.every(v => checked.has(v.id))
  const filtered = !!keyword || !!groupId || !!access || !!tags.length
  const blocked = !!picked.find(id => !list.some(s => s.id === id))
  const overLimit = picked.length > 32
  function refresh() {
    void agents.reload(); void catalog.reload(); void teams.reload(); void ssh.reload(); void capabilities.reload()
  }
  function filter(key: string, value?: string) {
    replaceQuery(q => { if (value) q.set(key, value); else q.delete(key) })
  }
  function clearFilters() {
    search('')
    filterTags([])
    replaceQuery(q => { q.delete('group'); q.delete('access'); q.delete('sort') })
  }
  function close() {
    open(undefined)
    if (params.has('create')) filter('create')
  }
  const relation = { client, manageable, groups, servers: list, manage: editGroups }
  const pending = read && !catalog.data && !catalog.error
  const failure = catalog.error || teams.error || ssh.error || capabilities.error
  const onlyGroup = !!group && !access && !keyword && !tags.length
  const selectable = (canOperate || canTest || editGroups || !!Monitoring) && !!list.length
  const byId = new Map(list.map(v => [v.id, v]))
  const tools: Tools = { account, operate: canOperate, inspect: !!Monitoring, test: canTest ? test : undefined,
    ready: id => !!status.get(id)?.probeRevision && status.get(id)?.nodeRevision === byId.get(id)?.revision }
  function test(ids: string[], source?: NodeGroup) {
    const targets = ids.map(id => byId.get(id)).filter((v): v is Server => !!v)
    if (ids.length === targets.length) startTests(targets.map(server => ({ server, status: statusOf(server) })), source)
  }
  const rows: ServerItem[] = detail || !directory ? [] : matches.map(server => ({
    server, agent: agentFor(server), now, status: statusOf(server), groups: lookup.get(server.id) ?? [], manage: manageable.has(server.id),
    selectable: canOperate || canTest || !!Monitoring || editGroups && manageable.has(server.id),
    selected: checked.has(server.id), operate: canOperate && has(account, 'ops.command'),
    toggle: on => select(on ? [...picked, server.id] : picked.filter(id => id !== server.id)),
    edit: () => open({ server }), test: () => test([server.id]),
  }))
  return <div className={s.stack}>
    {results}
    {Terminal && terminal && !context.interrupted && <Suspense fallback={null}>
      <Terminal client={client} now={now} servers={terminal} ssh={seeSSH} agents={seeAgent ? agents.data ?? [] : undefined}
        close={() => showTerminal(undefined)} />
    </Suspense>}
    {failure && <Alert type="warning" title={failure} action={<Button onClick={refresh}>重试</Button>} />}
    {agents.error && !detail && <Alert type="warning" title={agents.error} />}
    {notice && <Alert type="success" title={notice} closable={{ onClose: () => notify('') }} />}
    {detail ? pending ? <LoadState state="loading" /> : !target ? <Alert type="warning"
      title="该服务器已移除或当前账号不可查看" action={<PageLink to="servers" label="返回服务器管理" />} /> :
      <ServerDetail context={context} key={target.id} server={target} refresh={refresh} agent={agentFor(target)} now={now}
        agentError={agents.error || (agents.data && !agentFor(target) ? '未获此服务器接入查看权限或节点已变更，请刷新核对。' : '')}
        status={statusOf(target)} groups={lookup.get(target.id) ?? []} manage={manageable.has(target.id)}
        edit={(remove, endpoint) => open({ server: target, remove, endpoint })} /> : <>
      <div className={css.head}>
        <PageHeader title="服务器管理" actions={<>
          {read && <Button aria-label="刷新" title="刷新" icon={<ReloadOutlined />} onClick={refresh} />}
          {inGroups && editGroups && <Button type="primary" icon={<PlusOutlined />} aria-label="新建分组" onClick={() => amend({})}>新建分组</Button>}
          {directory && create && <Button type="primary" icon={<PlusOutlined />} onClick={() => open({})}>接入服务器</Button>}
        </>} />
      </div>
      {(seeGroups || Monitoring || Policy) && <nav className={css.nav} aria-label="服务器资源">
        <Button type="text" aria-current={directory ? 'page' : undefined}
          onClick={() => replaceQuery(q => { q.delete('view'); q.delete('nodes') })}>服务器</Button>
        {seeGroups && <Button type="text" aria-current={inGroups ? 'page' : undefined}
          onClick={() => replaceQuery(q => { q.set('view', 'groups'); q.delete('nodes') })}>服务器分组</Button>}
        {Monitoring && <Button type="text" aria-current={compare ? 'page' : undefined}
          onClick={() => filter('view', 'compare')}>资源对比</Button>}
        {Monitoring && <Button type="text" aria-current={maintenance ? 'page' : undefined}
          onClick={() => filter('view', 'maintenance')}>维护窗口</Button>}
        {Policy && <Button type="text" aria-current={settings ? 'page' : undefined}
          onClick={() => filter('view', 'monitor-policy')}>监控策略</Button>}
      </nav>}
      {!read ? <Alert type="info" title="可登记服务器，查看清单需要分配服务器读取权限。" /> :
        pending || inGroups && !teams.data && !teams.error ? <LoadState state="loading" /> :
        (compare || maintenance || settings) && MonitorPanel ? <Suspense fallback={<LoadState state="loading" />}>
          <MonitorPanel client={client} servers={list} initial={initial} groups={groups} ops={canOperate && has(account, 'ops.configure')}
            delivery={has(account, 'platform.modules')} docker={has(account, 'containers.read')} />
        </Suspense> : inGroups ? <ServerGroups {...relation} tools={tools} statusOf={statusOf} edit={amend} /> : <>
          <div className={css.stats}>
            <span>全部服务器<strong>{list.length}</strong></span>
            {seeSSH && ssh.data && <>
              <span>上次测试通过<strong>{list.filter(v => keyOf(statusOf(v)) === 'connected').length}</strong></span>
              <span>待接入<strong>{list.filter(v => keyOf(statusOf(v)) === 'pending').length}</strong></span>
              <span>需检查<strong>{list.filter(v => keyOf(statusOf(v)) === 'issue').length}</strong></span>
            </>}
          </div>
          <div className={css.filters}>
            <Input allowClear aria-label="搜索服务器" className={css.search} prefix={<SearchOutlined />} value={term}
              placeholder={seeSSH ? '名称、IP、SSH 用户、标签或说明' : '名称、IP、标签或说明'} onChange={e => search(e.target.value)} />
            {seeGroups && teams.data && <GroupFilter className={css.filter} label="筛选服务器分组"
              count={list.length} ungrouped={list.filter(v => !lookup.has(v.id)).length}
              groups={groups} selected={groupId} change={v => filter('group', v)} />}
            {(!!tagChoices.length || !!tags.length) && <Select className={css.filter} aria-label="筛选服务器标签" mode="multiple"
              allowClear maxTagCount="responsive" placeholder="同时包含标签" value={tags} onChange={filterTags}
              options={tagChoices.map(value => ({ value, label: value }))} />}
            {seeSSH && <>
              <Select className={css.filter} aria-label="按 SSH 状态筛选" allowClear placeholder="全部接入状态" value={access || undefined}
                onChange={v => filter('access', v)} options={[
                  { value:'connected', label:'上次测试通过' }, { value:'trusted', label:'已核验未测试' },
                  { value:'pending', label:'待接入' }, { value:'issue', label:'需检查' },
                ]} />
              {Monitoring && <Select className={css.filter} aria-label="按资源占用排序" value={metric ?? 'name'}
                onChange={v => filter('sort', v === 'name' ? '' : v)} options={[
                  { value:'name', label:'按名称排序' }, { value:'cpu', label:'CPU 占用最高' },
                  { value:'memory', label:'内存占用最高' }, { value:'disk', label:'磁盘占用最高' },
                  { value:'rootDisk', label:'根盘占用最高' }, { value:'rx', label:'接收速率最高' },
                  { value:'tx', label:'发送速率最高' },
                ]} />}
            </>}
            {filtered && <Button type="text" onClick={clearFilters}>清空筛选</Button>}
          </div>
          <div className={css.actions}>
            {selectable &&
              <Checkbox disabled={!matches.length} checked={allOn} indeterminate={!allOn && matches.some(v => checked.has(v.id))}
                onChange={e => select(e.target.checked ? Array.from(new Set([...picked,...matches.map(v => v.id)])) :
                  picked.filter(id => !matches.some(v => v.id === id)))}>全选本页 · {matches.length}</Checkbox>}
            {canOperate && <PageLink to="ops" params={{ view:'targets' }} label="常用目标" />}
            <div className={css.switch} role="group" aria-label="服务器显示方式">
              <Button type="text" icon={<AppstoreOutlined />} title="卡片" aria-label="卡片" aria-pressed={!table} onClick={() => switchView(false)} />
              <Button type="text" icon={<TableOutlined />} title="表格" aria-label="表格" aria-pressed={table} onClick={() => switchView(true)} />
            </div>
          </div>
          {selectable && (!!picked.length || onlyGroup) && <div className={picked.length ? css.picked : undefined}>
            <div className={css.actions}>
              {onlyGroup && !picked.length && group.members.every(m => byId.get(m.id)?.revision === m.revision) &&
                <TargetActions tools={tools} command="按组控制" group={group} ids={group.members.map(m => m.id)} />}
              {!!picked.length && <>
                <strong>已选 {picked.length} 台</strong>
                {!blocked && !overLimit && Terminal && (seeSSH || seeAgent) &&
                  <Button disabled={context.interrupted} onClick={() => showTerminal(picked.map(id => byId.get(id)!))}>模拟终端</Button>}
                {!blocked && !overLimit && <TargetActions tools={tools} ids={picked} />}
                {canGroup && <Button onClick={() => amend({ ids: picked })}>所选建组</Button>}
                {canGroup && !!groups.length && <Button onClick={() => amend({ ids:picked, append:true })}>加入已有分组</Button>}
                <Button type="text" icon={<CloseOutlined />} onClick={() => select([])}>清空选择</Button>
              </>}
            </div>
            {blocked && <Alert type="warning" title="所选服务器可见范围已变化，请清空选择后重新勾选。" />}
            {overLimit && (canOperate || canTest || Monitoring) && <span className={s.muted}>手选最多 32 台，请分批选择或改用服务器分组。</span>}
            {picked.some(id => !matches.some(v => v.id === id)) && !blocked &&
              <div className={css.info}>含筛选范围外的服务器。所选目标为 {picked.map(id => list.find(v => v.id === id)?.name).join('、')}</div>}
          </div>}
          {group && <div className={css.info}>
            <strong>{group.name} · {group.members.length} 台服务器</strong>
            {group.description && <div>{group.description}</div>}
            {groups.some(g => g.id !== group.id && g.name === group.name) && <div>分组编号 {group.id}</div>}
          </div>}
          {ungrouped && <div className={s.muted}>未分组只按当前可见的服务器分组判断。</div>}
          {groupId && !ungrouped && (!seeGroups || teams.data) && !group && <Alert type="warning" title="此分组不可用，请重新选择。" />}
          {!matches.length && !failure && <Alert type="info" showIcon
            title={filtered ? '没有匹配的服务器' : '还没有服务器'}
            description={filtered ? '请检查搜索条件或分组成员。' : create ? '点击「接入服务器」，填写名称。仅使用节点代理时可留空主机地址。' : '请联系管理员分配可见的服务器。'} />}
          {!!rows.length && (table ? <ServerTable rows={rows} ssh={seeSSH} metrics={!!Monitoring} /> :
            <div className={css.rows}>{rows.map(item => <ServerCard key={item.server.id} {...item} />)}</div>)}
        </>}
    </>}
    {edit && <ServerEditor {...edit} client={client} seeSSH={seeSSH} seeAgent={seeAgent} close={close} saved={(n, more, agent) => {
      refresh()
      if (more) return
      close()
      if (n.retired) {
        select(picked.filter(id => id !== n.id))
        if (detail) afterSave('/console/servers')
      } else if (!edit.server && read) {
        afterSave('/console/servers?' + new URLSearchParams({ server: n.id, ...(agent ? {tab:'agent'} : seeSSH && {tab:'ssh'}) }))
      }
      notify(n.retired ? '已移除服务器' : '已保存服务器「' + n.name + '」')
    }} />}
    {membership && <GroupEditor {...relation} draft={membership} close={() => amend(undefined)}
      saved={g => { amend(undefined); select([]); refresh(); notify((g.retired ? '已移除' : '已保存') + '分组「' + g.name + '」') }} />}
  </div>
}
