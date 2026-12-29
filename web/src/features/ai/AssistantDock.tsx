import { lazy, Suspense, useEffect, useId, useRef, useState } from 'react'
import { DoubleRightOutlined, RobotOutlined } from '@ant-design/icons'
import { Button, Spin } from 'antd'
import { PageLink } from '../../patterns/Navigation'
import type { Context } from '../account/Workspace'
import type { Guides } from './conversationState'
import s from './AssistantDock.module.css'

const QuickChat = lazy(() => import('./QuickChat'))

// Keep this outside the page's navigation entry. Closing the drawer should not
// navigate, unmount an editor or copy either draft to URL/browser storage.
export default function AssistantDock(props: Context & { onPage: boolean; guides?: Guides }) {
  const [opened, set] = useState(false)
  const [visited, mount] = useState(false)
  const launcher = useRef<HTMLButtonElement>(null)
  const pane = useRef<HTMLElement>(null)
  const id = useId()
  const open = opened && !props.onPage
  useEffect(() => {
    if (props.onPage) set(false)
    if (!open) return
    pane.current?.focus({ preventScroll: true })
  }, [open, props.onPage])
  function close() {
    set(false)
    requestAnimationFrame(() => launcher.current?.focus({ preventScroll: true }))
  }
  return <>
    {!props.onPage && !open && <button ref={launcher} type="button" aria-label="展开 AI 助手" title="展开 AI 助手"
      aria-controls={id} aria-expanded={false} className={s.pin} onClick={() => { mount(true); set(true) }}>
      <RobotOutlined aria-hidden="true" /><span>AI</span><span>助手</span>
    </button>}
    <aside ref={pane} id={id} tabIndex={-1} aria-label="系统 AI 助手" hidden={!open} className={s.drawer}
      data-assistant-dock={open ? 'open' : 'closed'} onKeyDown={e => {
        if (e.key === 'Escape' && !e.nativeEvent.isComposing && !e.defaultPrevented) {
          e.stopPropagation()
          close()
        }
      }}>
      <header className={s.header}>
        <span className={s.logo}><RobotOutlined aria-hidden="true" /></span>
        <strong>AI 助手</strong>
        <PageLink to="ai" params={{ section: 'chat' }} label="完整助手" newTab />
        <Button type="text" aria-label="收起 AI 助手" title="收起 AI 助手" icon={<DoubleRightOutlined />} onClick={close} />
      </header>
      {visited && <Suspense fallback={<Spin className={s.loading} />}>
        <QuickChat {...props} open={open} />
      </Suspense>}
    </aside>
  </>
}
