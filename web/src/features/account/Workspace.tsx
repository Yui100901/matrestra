import { lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { AuditOutlined, KeyOutlined, SearchOutlined, SolutionOutlined, ApartmentOutlined, AppstoreOutlined, LogoutOutlined, SafetyOutlined, TeamOutlined } from '@ant-design/icons'
import type { Account } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { features } from '@features'
import { Shell } from '../../patterns/Shell'
import { LoadState } from '../../ui'
import Security from './Security'
import s from './account.module.css'

const Members = lazy(() => import('./Members'))
const Spaces = lazy(() => import('./Spaces'))
const Modules = lazy(() => import('./Modules'))
const Roles = lazy(() => import('../authorization/Roles'))
const Grants = lazy(() => import('../authorization/Grants'))
const Effective = lazy(() => import('../authorization/Effective'))
const Audit = lazy(() => import('../authorization/Audit'))
const Capabilities = lazy(() => import('../authorization/Capabilities'))
const pages = [
  { id: 'security', label: '个人安全', icon: <SafetyOutlined />, permission: '', Page: Security },
  { id: 'members', label: '成员管理', icon: <TeamOutlined />, permission: 'iam.members', Page: Members },
  { id: 'capabilities', label: '我的权限', icon: <SolutionOutlined />, permission: '', Page: Capabilities },
  { id: 'roles', label: '角色管理', icon: <KeyOutlined />, permission: 'iam.roles', Page: Roles },
  { id: 'grants', label: '授权记录', icon: <AuditOutlined />, permission: 'iam.bindings', Page: Grants },
  { id: 'effective', label: '权限试算', icon: <SearchOutlined />, permission: 'iam.bindings', Page: Effective },
  { id: 'audit', label: '空间审计', icon: <AuditOutlined />, permission: 'platform.audit', Page: Audit },
  { id: 'spaces', label: '空间管理', icon: <ApartmentOutlined />, permission: 'platform.spaces', Page: Spaces },
  { id: 'modules', label: '模块管理', icon: <AppstoreOutlined />, permission: 'platform.modules', Page: Modules },
  ...features.filter(entry => !entry.standalone),
].map(item => ({ ...item, href: '/console/' + item.id }))

function mayLeave() {
  return window.dispatchEvent(new Event('matrestra-leave', { cancelable: true }))
}

export type Context = { generation: number; client: Client; account: Account; refresh: (notice?: string) => void }

export default function Workspace(props: Context) {
  const { client, account, refresh } = props
  const visible = (point: string) => !point || account.permissions.includes(point) || account.scoped.includes(point)
  const links = pages.filter(p => (Array.isArray(p.permission) ? p.permission.some(visible) : visible(p.permission))
    && (p.id !== 'effective' || account.permissions.includes('iam.members'))
    && (!account.mustChange || p.id === 'security'))
  const [path, setPath] = useState(location.pathname)
  const [transition, setTransition] = useState(false)
  const [error, setError] = useState('')
  const direct = account.mustChange ? undefined : features.find(entry => entry.standalone && path === '/console/' + entry.id)
  const page = account.mustChange || ['/', '/console', '/console/'].includes(path)
    ? pages[0] : links.find(item => item.href === path)

  useEffect(() => {
    const back = () => {
      if (mayLeave()) setPath(location.pathname)
      else history.pushState(null, '', path)
    }
    window.addEventListener('popstate', back)
    return () => window.removeEventListener('popstate', back)
  }, [path])
  useEffect(() => {
    document.title = (direct?.label ?? page?.label ?? '无访问权限') + ' · Matrestra'
  }, [page, direct])

  // Dispose before switching. No old reads or subscriptions may repopulate
  // the new view, even when the response arrives after the cookie rotates.
  async function leave(space?: string) {
    if (transition || !mayLeave()) return
    const op = new Client(account.space.id)
    setTransition(true)
    setError('')
    client.dispose()
    try {
      if (space) await op.call('switchSpace', { id: space })
      else await op.call('logout', undefined)
      history.replaceState(null, '', '/console/security')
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

  return <Shell links={links} active={page?.id ?? ''} navigate={href => {
    if (href !== path && !mayLeave()) return
    if (href !== path) history.pushState(null, '', href)
    setPath(href)
    window.scrollTo(0, 0)
  }} context={account.spaces.length > 1
    ? <Select aria-label="切换空间" value={account.space.id} className={s.spaceSelect}
      options={account.spaces.map(space => ({ value: space.id, label: space.name + ' · ' + space.slug }))}
      onChange={value => void leave(value)} />
    : <span>{account.space.name}</span>}
    actions={<>
      <span className={s.username}>{account.member.displayName}</span>
      <Button icon={<LogoutOutlined aria-hidden="true" />} onClick={() => void leave()}>退出</Button>
    </>} footer={account.space.slug}>
    <Suspense fallback={<LoadState state="loading" />}>
      {page ? <page.Page key={['roles', 'grants'].includes(page.id) ? page.id : page.id + '-' + account.revision + '-' + props.generation} {...props} /> : <LoadState state="forbidden" />}
    </Suspense>
  </Shell>
}
