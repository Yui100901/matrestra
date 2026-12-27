import { useRef, useState } from 'react'
import type { Scope } from '../../api/generated'
import CopyValue from '../../patterns/CopyValue'
import type { Directory } from './shared'
import { dimensions, scopeKey, wildcard } from './scopeLabels'
import s from './access.module.css'

type Expansion = { record: string; keys: Set<string> }

// Name-based filtering can temporarily hide a row during revalidation.
// Remember only the record and exact tuple for the lifetime of this page.
export function useScopeExpansion() {
  const keys = useRef(new Set<string>())
  return (record: string): Expansion => ({ record, keys: keys.current })
}

export function ScopeDetails({ scope, label, memory, unnamed }: { scope: Scope; label?: string; memory?: Expansion; unnamed?: boolean }) {
  const key = JSON.stringify([memory?.record, scopeKey(scope)])
  const [open, show] = useState(() => memory?.keys.has(key) ?? false)
  return <details className={s.scope} open={open} onToggle={event => {
    const visible = event.currentTarget.open
    if (visible) memory?.keys.add(key)
    else memory?.keys.delete(key)
    show(visible)
  }}>
    <summary>{label && <><span>{label}</span> · </>}<span className={s.muted}>
      {wildcard(scope) ? '含未来资源 · ' : unnamed && '当前不可查看名称，请按编号'}核对四维</span></summary>
    {open && <>
      {wildcard(scope) && <span className={s.muted}>* 包括该维度现有及未来的全部资源。</span>}
      {dimensions.map(([key, title]) => <span className={s.coordinate} key={key}>
        <span className={s.muted}>{title}</span>
        <code>{scope[key]}</code>
        <CopyValue value={scope[key]} label={'复制' + title + '编号'} compact />
      </span>)}
      <CopyValue label="复制完整范围" value={JSON.stringify(scope)} />
    </>}
  </details>
}

export function ScopeList({ data, scopes, roleId, memory }: {
  data: Directory; scopes: Scope[]; roleId: string; memory?: Expansion
}) {
  const permissions = data.roles.find(r => r.id === roleId)?.permissions ?? []
  return <>{scopes.map(sc =>
    <ScopeDetails key={scopeKey(sc)} scope={sc} memory={memory} label={data.scopeLabels.text(sc, permissions)}
      unnamed={data.state === 'ready' && !data.scopeLabels.subject(sc, permissions)} />)}</>
}
