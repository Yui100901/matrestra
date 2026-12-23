import type { PropsWithChildren, ReactNode } from 'react'
import { Alert, Button, Empty, Spin } from 'antd'
import s from './ui.module.css'

export function PageHeader({ title, description, actions }: {
  title: string; description?: ReactNode; actions?: ReactNode
}) {
  return <div className={s.header}>
    <div><h1>{title}</h1>{description && <p>{description}</p>}</div>
    {actions && <div className={s.actions}>{actions}</div>}
  </div>
}

export function Panel({ title, extra, children }: PropsWithChildren<{ title?: string; extra?: ReactNode }>) {
  return <section className={s.panel}>
    {title && <div className={s.panelHead}><h2>{title}</h2>{extra}</div>}
    {children}
  </section>
}

export function Status({ tone = 'neutral', children, icon }: PropsWithChildren<{
  tone?: 'neutral' | 'danger' | 'warning' | 'success'; icon?: ReactNode
}>) {
  return <span className={s.status} data-tone={tone}>{icon || <span aria-hidden="true" />}{children}</span>
}

export function LoadState({ state, retry }: {
  state: 'loading' | 'empty' | 'error' | 'forbidden' | 'disabled'
  retry?: () => void
}) {
  if (state === 'empty') return <Empty description="暂无数据" />
  if (state === 'loading') return <div className={s.loading} role="status"><Spin /> 正在加载</div>
  return <Alert showIcon type={state === 'error' ? 'error' : 'warning'}
    title={{ error: '加载失败，请稍后重试', disabled: '当前模块已停用', forbidden: '没有访问权限' }[state]}
    action={state === 'error' && retry && <Button onClick={retry}>重试</Button>} />
}
