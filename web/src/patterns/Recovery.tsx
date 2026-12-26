import { Component, type PropsWithChildren } from 'react'
import { Alert, Button } from 'antd'
import { Failure } from '../api/client'
import s from './Fields.module.css'

export function connectionMessage(err: unknown) {
  if (!navigator.onLine) return '当前网络已断开'
  return err instanceof Failure ? '服务接口暂不可用' : '暂时无法连接服务'
}

// A retry belongs to the caller and must be a read. Never replay the
// request that happened to be in flight when the connection was lost.
export function Recovery({ title, retry, label = '重试读取', busy }: {
  title: string; retry?: () => void; label?: string; busy?: boolean
}) {
  return <Alert showIcon type="error" title={title} description={<div className={s.stack}>
    <span>{retry ? '重试只会重新读取信息。' : '请检查网络。若版本已更新，请重新加载当前页。'}
      重新加载会丢失未保存的修改和暂存内容。提交结果不明时，请先核对记录。</span>
    <div className={s.actions}>
      {retry && <Button type="primary" loading={busy} disabled={busy} onClick={retry}>{label}</Button>}
      <Button onClick={() => location.reload()}>重新加载当前页</Button>
    </div>
  </div>} />
}

// Vite rethrows the original preload error into React.lazy. Keep only
// its identity. Never print URLs or import errors in the recovery UI.
const resources = new WeakSet<Error>()
window.addEventListener('vite:preloadError', event => { resources.add(event.payload) })

export class PageBoundary extends Component<PropsWithChildren> {
  override state = { title: '' }
  static getDerivedStateFromError(error: unknown) {
    return { title: error instanceof Error && resources.has(error) ? '页面资源加载失败' : '页面显示失败' }
  }
  override render() {
    return this.state.title ? <Recovery title={this.state.title} /> : this.props.children
  }
}
