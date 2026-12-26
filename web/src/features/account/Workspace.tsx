import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Alert, Button, Dropdown, Select } from 'antd'
import { AuditOutlined, HomeOutlined, IdcardOutlined, SearchOutlined, SolutionOutlined, BankOutlined, BlockOutlined, LogoutOutlined, SafetyOutlined, TeamOutlined, KeyOutlined, UserOutlined, LayoutOutlined, DownOutlined, HistoryOutlined } from '@ant-design/icons'
import type { Account } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { features } from '@features'
import type { Entry } from '../packages/core'
import { requestLeave } from '../../patterns/useDraft'
import { Shell } from '../../patterns/Shell'
import { NavigationContext, nodeHref, PageLink, type WorkspaceSelection } from '../../patterns/Navigation'
import { useVisits } from '../../patterns/visits'
import { LoadState } from '../../ui'
import Security from './Security'
import Home, { section, sections } from './Home'
import MenuPreferences, { useMenuLayout } from './MenuPreferences'
import { groups, workspaceMenu } from './menuLayout'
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
  { id: 'grants', label: '授权记录', icon: <AuditOutlined />, permission: 'iam.bindings', Page: Grants },
  { id: 'grant-groups', label: '授权组', icon: <TeamOutlined />, permission: 'iam.bindings', Page: GrantGroups },
  { id: 'delegation', label: '委派上限', icon: <KeyOutlined />, permission: 'iam.delegation', Page: Delegation },
  { id: 'effective', label: '权限试算', icon: <SearchOutlined />, permission: 'iam.bindings', Page: Effective },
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

export default function Workspace(props: Context) {
  const { client, account, refresh } = props
  const passwordPrompt = account.mustChange || account.passwordChangeRecommended
  const visible = (point: string) => !point || account.permissions.includes(point) || account.scoped.includes(point)
  const links = pages.filter(p => (Array.isArray(p.permission) ? p.permission.some(visible) : visible(p.permission))
    && (!p.requires || p.requires.every(visible))
    && (!p.available || p.available(account))
    && (p.id !== 'effective' || account.permissions.includes('iam.members'))
    && (!passwordPrompt || p.id === 'security')).map(p => ({ ...p, section: section(p.id) }))
  const workspace = useMemo<WorkspaceSelection>(() => ({
    project: history.state?.reselectProject ? null : undefined,
  }), [client, account.space.id, account.member.id])
  const [recent, remember] = useState<string[]>([])
  const { entry, route, navigate, openSection, replaceQuery, returnPath } = useVisits()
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
    !(page.id === 'projects' && ['delivery', 'scenes'].includes(params.get('from') ?? ''))
  const node = page?.nodeTarget ? params.get('node') ?? '' : ''
  // These editors revalidate access in place so unrelated grants do not
  // discard a draft. Losing page access still unmounts the editor.
  const pageKey = page && (['roles', 'grants', 'grant-groups', 'delegation', 'devices'].includes(page.id) ? page.id : page.id + '-' + account.revision + '-' + props.generation)
  const destinations = links.map(p => ({ ...p, href: p.nodeTarget ? nodeHref(p.href, node) : p.href }))
  const layout = useMenuLayout()
  const trigger = useRef<HTMLButtonElement>(null)
  const [preferences, configure] = useState(false)
  const menu = workspaceMenu(destinations, layout.compact, pageId ?? '')
  const order = layout.compact.length ? groups.map(g => g.title) : sections.map(([name]) => name)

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

  const Search = links.find(v => v.Search && v.nodeTarget?.some(visible))?.Search
  return <Shell links={passwordPrompt ? destinations : menu.links} extraSearch={Search && ((term, go) =>
    <Search key={account.revision} client={client} term={term} go={go} />)} order={order} active={page?.id ?? ''} navigate={openSection} context={account.spaces.length > 1
    ? <Select aria-label="切换空间" value={account.space.id} className={s.spaceSelect}
      options={account.spaces.map(space => ({ value: space.id, label: space.name + ' · ' + space.slug }))}
      onChange={value => requestLeave(() => void leave(value), false)} />
    : <div className={s.space}>
      <span title={account.space.name + ' · ' + account.space.slug}>{account.space.name} · {account.space.slug}</span>
      {!passwordPrompt && (links.some(v => v.id === 'spaces')
        ? <Button type="link" size="small" onClick={() => navigate('/console/spaces')}>管理空间</Button>
        : <small>唯一可用空间</small>)}
    </div>}
    actions={<>
      {!passwordPrompt && <Dropdown trigger={['click']} menu={{
        items: [
          ...menu.personal.map(p => ({ key: p.href, icon: <span aria-hidden="true">{p.icon}</span>, label: p.accountLabel ?? p.label })),
          ...(menu.available.length ? [{ key: 'layout', icon: <LayoutOutlined aria-hidden="true" />, label: '导航布局' }] : []),
        ],
        onClick: ({ key, domEvent }) => {
          if (key !== 'layout') return navigate(key)
          // Enter must not also click the dialog's newly focused close button.
          domEvent.preventDefault()
          configure(true)
        },
      }}>
        <Button ref={trigger} aria-label="账号菜单" className={s.accountMenu} type="text" icon={<UserOutlined aria-hidden="true" />}>
          <span className={s.username}>{account.member.displayName}</span><DownOutlined aria-hidden="true" />
        </Button>
      </Dropdown>}
      {preferences && !passwordPrompt && <MenuPreferences {...layout} available={menu.available} close={() => {
        configure(false)
        requestAnimationFrame(() => trigger.current?.focus())
      }} />}
      <Button icon={<LogoutOutlined aria-hidden="true" />} onClick={() => requestLeave(() => void leave(), false)}>退出</Button>
    </>}>
    <NavigationContext.Provider value={{ workspace, links, recent, navigate, replaceQuery, params, node, selectNode, memory: entry.memory, hasReturn, localReturn }}>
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
    </NavigationContext.Provider>
  </Shell>
}
