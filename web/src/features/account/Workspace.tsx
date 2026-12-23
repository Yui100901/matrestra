import { lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { ApartmentOutlined, AppstoreOutlined, LogoutOutlined, SafetyOutlined, TeamOutlined } from '@ant-design/icons'
import type { Account } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { Shell } from '../../patterns/Shell'
import { LoadState } from '../../ui'
import Security from './Security'
import s from './account.module.css'

const Members = lazy(() => import('./Members'))
const Spaces = lazy(() => import('./Spaces'))
const Modules = lazy(() => import('./Modules'))
const pages = [
  { id: 'security', label: '个人安全', icon: <SafetyOutlined />, permission: '', Page: Security },
  { id: 'members', label: '成员管理', icon: <TeamOutlined />, permission: 'iam.members', Page: Members },
  { id: 'spaces', label: '空间管理', icon: <ApartmentOutlined />, permission: 'platform.spaces', Page: Spaces },
  { id: 'modules', label: '模块管理', icon: <AppstoreOutlined />, permission: 'platform.modules', Page: Modules },
].map(item => ({ ...item, href: '/console/' + item.id }))

export type Context = { client: Client; account: Account; refresh: (notice?: string) => void }

export default function Workspace(props: Context) {
  const { client, account, refresh } = props
  const links = pages.filter(p => !p.permission || account.permissions.includes(p.permission))
  const [path, setPath] = useState(location.pathname)
  const [transition, setTransition] = useState(false)
  const [error, setError] = useState('')
  const page = account.mustChange || ['/', '/console', '/console/'].includes(path)
    ? pages[0] : links.find(item => item.href === path)

  useEffect(() => {
    const back = () => setPath(location.pathname)
    window.addEventListener('popstate', back)
    return () => window.removeEventListener('popstate', back)
  }, [])
  useEffect(() => {
    document.title = (page?.label ?? '无访问权限') + ' · Matrestra'
  }, [page])

  // Dispose before switching. No old reads or subscriptions may repopulate
  // the new view, even when the response arrives after the cookie rotates.
  async function leave(space?: string) {
    if (transition) return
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

  return <Shell links={links} active={page?.id ?? ''} navigate={href => {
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
      {page ? <page.Page {...props} /> : <LoadState state="forbidden" />}
    </Suspense>
  </Shell>
}
