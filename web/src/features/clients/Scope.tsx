import type { ClientScope } from '../../api/generated'
import { schema } from '../scenes/common'
import s from './Clients.module.css'

export const when = (at: number) => new Date(at).toLocaleString('zh-CN', { hour12: false })

export function Scope({ value: v }: { value: ClientScope }) {
  return <div className={s.scope}>
    <dl>
      <dt>项目</dt><dd>{v.projectId}</dd>
      <dt>实例</dt><dd>{v.instanceId} · 绑定修订 {v.bindingRevision}</dd>
      <dt>授权有效期</dt><dd>{v.startsAt ? when(v.startsAt) : '立即生效'} 至 {when(v.expiresAt)}</dd>
      <dt>调用限制</dt><dd>每分钟 {v.ratePerMinute} 次 · 共 {v.quota} 次 · 最长 {v.timeoutSeconds} 秒</dd>
    </dl>
    <div>
      <strong>允许调用的操作</strong>
      {v.operations?.length ? v.operations.map(o => <div className={s.operation} key={o.key + '.' + o.version}>
        <b>{o.key} · v{o.version}</b>
        {o.inputs?.map(f => <div key={f.key}>{schema(f)}</div>)}
        {!!o.outputs?.length && <div>返回 {o.outputs.join('、')}</div>}
      </div>) : <span>　无</span>}
    </div>
    <div><strong>可读属性</strong>　{v.properties?.map(p => p.role + ' · ' + p.field).join('、') || '无'}</div>
    <div><strong>事件订阅</strong>　{v.events?.map(p => p.role + ' · ' + p.field).join('、') || '无'}</div>
  </div>
}
