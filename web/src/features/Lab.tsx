import { lazy, Suspense, useEffect, useState } from 'react'
import { ApartmentOutlined, IdcardOutlined, SafetyCertificateOutlined } from '@ant-design/icons'
import { App, Radio } from 'antd'
import { Shell } from '../patterns/Shell'
import { LoadState, Panel } from '../ui'
import { samples } from './lab/data'
import assembly from '@assembly'

const pages = [
  { id: 'roles', href: '/console/roles', label: '角色权限', icon: <IdcardOutlined />, Page: lazy(() => import('./lab/Roles')) },
  { id: 'licenses', href: '/console/licenses', label: '软件许可', icon: <SafetyCertificateOutlined />, Page: lazy(() => import('./lab/Licenses')) },
  { id: 'graph', href: '/console/graph', label: '执行图', icon: <ApartmentOutlined />, Page: lazy(() => import('./lab/Graph')) },
]
const query = new URLSearchParams(location.search)
const initial = query.get('state')
const resolve = (url: string) => pages.find(p => p.href === url.split('?')[0]) ?? pages[0]!

export function Console() {
  const [page, setPage] = useState(() => resolve(location.pathname))
  const [data, setData] = useState(samples)
  const [dirty, setDirty] = useState(false)
  const [editable, setEditable] = useState(query.get('role') !== 'viewer')
  const [conflict, setConflict] = useState(query.get('fault') === 'conflict')
  const [attempt, setAttempt] = useState(0)
  const [loading, setLoading] = useState(true)
  const { modal, message } = App.useApp()

  useEffect(() => {
    document.title = page.label + ' · Matrestra'
    const timer = setTimeout(() => setLoading(false), 120)
    return () => clearTimeout(timer)
  }, [page, attempt])

  function proceed(action: () => void) {
    if (!dirty) return action()
    modal.confirm({
      title: '放弃未保存的修改？', content: '离开后将恢复上次保存的内容。',
      okText: '放弃修改', cancelText: '继续编辑', okButtonProps: { danger: true },
      onOk: () => { setDirty(false); action() },
    })
  }
  function navigate(href: string) {
    if (page.href === href) return
    proceed(() => {
      history.pushState(null, '', href)
      setLoading(true)
      setPage(resolve(href))
      window.scrollTo(0, 0)
    })
  }

  useEffect(() => {
    const pop = () => {
      if (dirty) {
        const target = location.pathname
        history.pushState(null, '', page.href)
        navigate(target)
      } else {
        setPage(resolve(location.pathname))
      }
    }
    const leave = (event: BeforeUnloadEvent) => { if (dirty) event.preventDefault() }
    window.addEventListener('popstate', pop)
    window.addEventListener('beforeunload', leave)
    return () => {
      window.removeEventListener('popstate', pop)
      window.removeEventListener('beforeunload', leave)
    }
  })

  const state = loading ? 'loading'
    : initial === 'error' && attempt === 0 ? 'error'
    : initial === 'disabled' || initial === 'empty' || initial === 'forbidden' ? initial : undefined

  return <Shell context="星海空间" links={pages} active={page.id} navigate={navigate}
    actions={<Radio.Group optionType="button" aria-label="样板权限" value={editable ? 'edit' : 'view'}
      options={[{ value: 'edit', label: '编辑' }, { value: 'view', label: '只读' }]}
      onChange={e => {
        const next = e.target.value === 'edit'
        proceed(() => setEditable(next))
      }} />}
    footer={`布局样板 · ${assembly.some(m => m.id === 'reports') ? '全量' : '精简'}`}>
    {state ? <Panel><LoadState state={state} retry={() => { setLoading(true); setAttempt(v => v + 1) }} /></Panel>
      : <Suspense fallback={<LoadState state="loading" />}>
        <page.Page key={page.id + String(editable)} data={data} editable={editable} dirty={setDirty} save={next => {
          if (!editable) return false
          if (conflict) { setConflict(false); return false }
          setData(next)
          setDirty(false)
          void message.success('已保存到本次样板')
          return true
        }} />
      </Suspense>}
  </Shell>
}
