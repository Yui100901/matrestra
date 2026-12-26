import { useState } from 'react'
import type { Scope } from '../../api/generated'
import CopyValue from '../../patterns/CopyValue'
import type { Directory } from './shared'
import { dimensions, scopeKey, wildcard } from './scopeLabels'
import s from './access.module.css'

export function ScopeDetails({ scope, label }: { scope: Scope; label?: string }) {
  const [open, show] = useState(false)
  return <details className={s.scope} onToggle={event => show(event.currentTarget.open)}>
    <summary>{label && <><span>{label}</span> · </>}<span className={s.muted}>{wildcard(scope) && '含未来资源 · '}核对四维</span></summary>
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

export function ScopeList({ data, scopes, roleId }: { data: Directory; scopes: Scope[]; roleId: string }) {
  const permissions = data.roles.find(r => r.id === roleId)?.permissions ?? []
  return <>{scopes.map(sc =>
    <ScopeDetails key={scopeKey(sc)} scope={sc} label={data.scopeLabels.text(sc, permissions)} />)}</>
}
