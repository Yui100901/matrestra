import { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { Alert, Button, Dropdown } from 'antd'
import { AuditOutlined, HomeOutlined, IdcardOutlined, SearchOutlined, SolutionOutlined, BankOutlined, BlockOutlined, LogoutOutlined, SafetyOutlined, TeamOutlined, KeyOutlined, UserOutlined, DownOutlined, HistoryOutlined } from '@ant-design/icons'
import type { Account } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { features } from '@features'
import type { Entry } from '../packages/core'
import { requestLeave } from '../../patterns/useDraft'
import { Shell } from '../../patterns/Shell'
import { NavigationContext, nodeHref, PageLink, type WorkspaceSelection } from '../../patterns/Navigation'
import { useVisits } from '../../patterns/visits'
import { targetParam } from '../../patterns/targetParam'
import { LoadState } from '../../ui'
import Security from './Security'
import SpacePicker from './SpacePicker'
import GlobalSearch from './GlobalSearch'
import Home, { section } from './Home'
import { workspaceMenu } from './menuLayout'
import { notificationViews } from './notificationViews'
import s from './account.module.css'

const Members = lazy(() => import('./Members'))
const Spaces = lazy(() => import('./Spaces'))
const Modules = lazy(() => import('./Modules'))
const Roles = lazy(() => import('../authorization/Roles'))
const Grants = lazy(() => import('../authorization/Grants'))
const GrantGroups = lazy(() => import('../authorization/GrantGroups'))
const Delegation = lazy(() => import('../authorization/DelegationPage'))
const Effective = lazy(() => import('../authorization/Effective'))
const Audit = lazy(() => import('../authorization/Audit'))
const Capabilities = lazy(() => import('../authorization/Capabilities'))
const pages: (Entry & { href: string })[] = [
  { id: 'home', label: '工作台', icon: <HomeOutlined />, permission: '', Page: Home },
  { id: 'security', label: '个人安全', icon: <SafetyOutlined />, permission: '', Page: Security },
  { id: 'members', label: '成员管理', icon: <TeamOutlined />, permission: 'iam.members', Page: Members },
  { id: 'capabilities', label: '我的权限', icon: <SolutionOutlined />, permission: '', Page: Capabilities },
  { id: 'roles', label: '角色管理', icon: <IdcardOutlined />, permission: 'iam.roles', Page: Roles },
  { id: 'grants', label: '授权记录', icon: <AuditOutlined />, permission: ['iam.bindings', 'iam.grants_read'], Page: Grants },
  { id: 'grant-groups', label: '授权组', icon: <TeamOutlined />, permission: 'iam.bindings', Page: GrantGroups },
  { id: 'delegation', label: '委派上限', icon: <KeyOutlined />, permission: ['iam.delegation', 'iam.limits_read'], Page: Delegation },
  { id: 'effective', label: '权限试算', icon: <SearchOutlined />, permission: ['iam.bindings', 'iam.effective_read'], Page: Effective,
    available: (account: Account) => account.permissions.includes('iam.effective_read') ||
      account.permissions.includes('iam.bindings') && account.permissions.includes('iam.members') },
  { id: 'audit', label: '空间审计', icon: <HistoryOutlined />, permission: 'platform.audit', Page: Audit },
  { id: 'spaces', label: '空间管理', icon: <BankOutlined />, permission: 'platform.spaces', Page: Spaces },
  { id: 'modules', label: '模块管理', icon: <BlockOutlined />, permission: 'platform.modules', Page: Modules },
  ...features.filter(entry => !entry.standalone),
].map(item => ({ ...item, href: '/console/' + item.id }))

export type Context = {
  generation: number; reconnect?: number; interrupted?: boolean
  accessCheck: number; refreshAccess: () => void
  client: Client; account: Account; refresh: (notice?: string) => void
}

export default function Workspace(props: Context & { checking: boolean }) {
  const { client, account, refresh } = props
  const passwordPrompt = account.mustChange || account.passwordChangeRecommended
  const visible = (point: string) => !point || account.permissions.includes(point) || account.scoped.includes(point)
  const links = pages.filter(p => (Array.isArray(p.permission) ? p.permission.some(visible) : visible(p.permission))
    && (!p.requires || p.requires.every(visible))
    && (!p.available || p.available(account))
    && (!passwordPrompt || p.id === 'security')).map(p => ({ ...p, section: section(p.id) }))
  const workspace = useMemo<WorkspaceSelection>(() => ({
    project: history.state?.reselectProject ? null : undefined,
  }), [client, account.space.id, account.member.id])
  const [recent, remember] = useState<string[]>([])
  const { entry, route, navigate, openSection, openSearchResult, replaceQuery, returnPath, returnFromProjectList } = useVisits()
  const previous = returnPath && links.find(v => v.href === returnPath ||
    (v.id === 'home' && ['/', '/console', '/console/'].includes(returnPath)))
  const [local, localReturn] = useState(false)
  const path = route.split('?', 1)[0]!
  const [transition, setTransition] = useState(false)
  const [error, setError] = useState('')
  const direct = passwordPrompt ? undefined : features.find(entry => entry.standalone && path === '/console/' + entry.id)
  const page = passwordPrompt ? links.find(item => item.id === 'security') :
    links.find(item => item.href === (['/', '/console', '/console/'].includes(path) ? '/console/home' : path))
  const pageId = page?.id
  useEffect(() => {
    if (pageId && pageId !== 'home' && !passwordPrompt) {
      remember(prev => [pageId, ...prev.filter(id => id !== pageId)].slice(0, 5))
    }
  }, [pageId, passwordPrompt])
  const params = new URLSearchParams(route.slice(path.length))
  const hasReturn = !!previous && !!page && !passwordPrompt &&
    !(page.id === 'projects' && (previous.id === 'projects' || ['delivery', 'scenes'].includes(params.get('from') ?? '')))
  const node = page?.nodeTarget ? params.get('node') ?? '' : ''
  // These editors revalidate access in place so unrelated grants do not
  // discard a draft. Losing page access still unmounts the editor.
  const keepEditor = (pageId === 'spaces' && !params.has('space')) ||
    ['members', 'roles', 'grants', 'grant-groups', 'delegation', 'devices'].includes(pageId ?? '')
  const pageKey = page && (keepEditor ? page.id : page.id + '-' + account.revision + '-' + props.generation)
  const delivery = links.find(p => p.id === 'delivery')
  const destinations = links.map(p => ({ ...p,
    keywords: p.id === 'projects' && delivery ? [...(p.keywords ?? []), delivery.id, delivery.label, ...(delivery.keywords ?? [])] : p.keywords,
    href: p.nodeTarget ? nodeHref(p.href, node) : p.href }))
  const notices = notificationViews(account, params)
  const menu = workspaceMenu(destinations, pageId ?? '', item => {
    if (item.id === 'inbox') return { ...item, label: '设备通知' }
    if (item.id === 'notifications') {
      return notices.items.map(({ key, label }, i) => ({
        ...item, label, icon: null, currentTab: pageId === item.id && notices.active === key,
        href: i ? item.href + '?view=' + key : item.href,
      }))
    }
    const key = ['containers', 'images'].includes(item.id) ? 'project'
      : ['products', 'licenses'].includes(item.id) ? 'product' : undefined
    if (!key) return item
    const id = targetParam(params, key)
    return id ? { ...item, href: item.href + '?' + new URLSearchParams({ [key]: id }) } : item
  })
  // Resolve both menu search fields to the authorized tab. Keep the original
  // route available by name without advertising administrator-only actions.
  const menuLinks = menu.links.flatMap(link => {
    if (link.id !== 'notifications') return [link]
    return [
      { ...link, keywords: link.keywords?.filter(name => name !== link.accountLabel) },
      ...notices.items.map(({ key, label, keywords }) => ({
        ...link, id: 'mail-' + key, href: link.href + '?view=' + key,
        label, keywords, domain: undefined, searchOnly: true,
      })),
    ]
  })

  function switchSpace(id: string) {
    if (!props.checking && id !== account.space.id && account.spaces.some(space => space.id === id)) {
      requestLeave(() => void leave(id), false)
    }
  }

  function selectNode(id: string) {
    if (page?.nodeTarget && node !== id) navigate(nodeHref(page.href, id), true)
  }
  useEffect(() => {
    document.title = (direct?.label ?? page?.label ?? '无访问权限') + ' · Matrestra'
  }, [page, direct])

  // Dispose before switching. No old reads or subscriptions may repopulate
  // the new view, even when the response arrives after the cookie rotates.
  async function leave(space?: string) {
    if (transition || client.signal.aborted) return
    const op = new Client(account.space.id)
    setTransition(true)
    setError('')
    client.dispose()
    try {
      if (space) await op.call('switchSpace', { id: space })
      else await op.call('logout', undefined)
      history.replaceState(space ? { reselectProject: true } : null, '', '/console/home')
      refresh(space ? '' : '已退出登录')
    } catch (err) {
      setError(reason(err))
    } finally {
      op.dispose()
    }
  }

  if (transition) return error
    ? <Alert type="error" showIcon title={error} action={<Button onClick={() => refresh()}>重新加载</Button>} />
    : <LoadState state="loading" />

  if (direct) return <Suspense fallback={<LoadState state="loading" />}>
    <direct.Page key={direct.id + '-' + account.revision + '-' + props.generation} {...props} />
  </Suspense>

  const AssistantDock = links.find(v => v.id === 'ai')?.AssistantDock
  const Search = links.find(v => v.Search && v.nodeTarget?.some(visible))?.Search
  return <NavigationContext.Provider value={{ workspace, links, recent, navigate, replaceQuery, params, node, selectNode, switchSpace, memory: entry.memory, hasReturn, returnPath, returnFromProjectList, localReturn }}>
    <Shell links={passwordPrompt ? destinations : menuLinks} extraSearch={Search && ((term, go) =>
      <Search key={account.revision} client={client} term={term} go={go} />)} active={page?.id ?? ''} navigate={openSection} context={account.spaces.length > 1
      // Never carry an open selection across a changed directory or session.
      ? <SpacePicker key={JSON.stringify([account.viewKey, account.space.id, account.spaces, props.interrupted])}
        account={account} checking={props.checking} select={switchSpace} />
      : <div className={s.space}>
        <span title={account.space.name + ' · ' + account.space.slug}>{account.space.name} · {account.space.slug}</span>
        {!passwordPrompt && (links.some(v => v.id === 'spaces')
          ? <Button type="link" size="small" onClick={() => navigate('/console/spaces')}>管理空间</Button>
          : <small>唯一可用空间</small>)}
      </div>}
      actions={<>
        {!passwordPrompt && <GlobalSearch key={account.space.id + '/' + account.member.id + '/' + account.revision + '/' + props.generation + '/' + entry.id}
          client={client} menu={menuLinks} links={destinations.map(p => ({ ...p, href: '/console/' + p.id }))} navigate={openSearchResult} />}
        {!passwordPrompt && AssistantDock && <AssistantDock {...props} onPage={pageId === 'ai'}
          key={JSON.stringify([account.viewKey, account.space.id, account.member.id, account.revision, props.generation])} />}
        {!passwordPrompt && <Dropdown trigger={['click']} menu={{
          items: menu.personal.map(p => ({
            key: p.id === 'notifications' ? p.href + '?view=email' : p.href,
            icon: <span aria-hidden="true">{p.icon}</span>, label: p.accountLabel ?? p.label,
          })),
          onClick: ({ key }) => navigate(key),
        }}>
          <Button aria-label="账号菜单" className={s.accountMenu} type="text" icon={<UserOutlined aria-hidden="true" />}>
            <span className={s.username}>{account.member.displayName}</span><DownOutlined aria-hidden="true" />
          </Button>
        </Dropdown>}
        <Button aria-label="退出" title="退出" type="text" className={s.logout} icon={<LogoutOutlined aria-hidden="true" />}
          onClick={() => requestLeave(() => void leave(), false)}><span>退出</span></Button>
      </>}>
      {account.spaceState && account.spaceState !== 'active' && <Alert showIcon type="warning"
        title={account.space.name + (account.spaceState === 'archived' ? ' 已归档' : ' 正在排空')}
        description="业务写入、调度与新派发已暂停。可切换到其他空间继续工作。"
        action={links.some(v => v.id === 'spaces') && <PageLink to="spaces" label="查看空间状态" params={{ space: account.space.id }} />} />}
      {previous && hasReturn && !local && <div className={s.back}>
        <Button type="link" onClick={() => history.back()}>返回{previous.label}</Button>
      </div>}
      <Suspense fallback={<LoadState state="loading" />}>
        {page ? <page.Page key={pageKey + '/' + entry.id} {...props} /> :
          <Alert showIcon type="warning" title="没有访问权限" description={<>
            {recent.some(id => path === '/console/' + id)
              ? '当前入口已关闭。模块可能正在排空、已停用或本人权限已变更。'
              : '此页面在当前空间不可用。'}请从工作台选择可用功能，或核对自己的权限。
            <div className={s.memberLinks}>
              <PageLink to="home" label="返回工作台" />
              <PageLink to="capabilities" label="查看我的权限" />
            </div>
          </>} />}
      </Suspense>
    </Shell>
  </NavigationContext.Provider>
}
