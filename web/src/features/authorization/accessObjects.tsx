import { useLayoutEffect } from 'react'
import { Select } from 'antd'
import type { Account, PermissionTarget, Scope } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { businessWords } from '../../patterns/businessWords'
import { matchesSearch, nameTerms } from '../../patterns/search'
import { describe } from '../account/moduleGuide'
import { objectScope, scopeName } from './shared'
import { dimensions } from './scopeLabels'
import s from './access.module.css'

export function listOwner(account: Account, canWrite: boolean) {
  return JSON.stringify([account.viewKey, account.space.id, account.member.id,
    account.permissions.includes('iam.members'), canWrite])
}

// An empty or repeated object ID is an invalid selection. It must never
// turn an explicit lookup into a query for everybody.
export function parameter(params: URLSearchParams, key: string) {
  const values = params.getAll(key)
  if (!values.length) return ''
  return values.length === 1 && values[0] ? values[0] : '\0'
}

export function targetFor(targets: PermissionTarget[], selection: { module: string; target: string }) {
  return targets.find(t => t.module === selection.module && t.id === selection.target)
}

export const coversResource = (sc: Scope, target: PermissionTarget) =>
  dimensions.every(([key]) => sc[key] === '*' || sc[key] === target.scope[key])

const key = (t: PermissionTarget) => JSON.stringify([t.module, t.id])
function option(t: PermissionTarget) {
  const label = t.name ? t.name + ' · ' + describe(t.module).title + ' · ' + t.module + ' · ' + objectScope(t) :
    t.module + ' · ' + objectScope(t)
  return { value: key(t), label, words: [label, ...nameTerms(t.name), t.id, scopeName(t.scope), describe(t.module).title, ...businessWords(t.module)] }
}

export function TargetFilter({ label, value, targets, disabled, select }: {
  label: string; value?: PermissionTarget; targets: PermissionTarget[]; disabled?: boolean
  select: (next: { module: string; target: string }) => void
}) {
  return <label className={s.label}>{label}
    <Select allowClear disabled={disabled} aria-label={label} placeholder="设备名、模块或完整范围"
      showSearch={{ filterOption: (q, v) => matchesSearch(q, ...(v?.words ?? [])) }}
      value={value && key(value)} options={targets.map(option)}
      optionRender={v => <span className={s.scopeOption}>{v.label}</span>}
      onChange={id => {
        const next = targets.find(t => key(t) === id)
        select({ module: next?.module ?? '', target: next?.id ?? '' })
      }} />
  </label>
}

// The form occupies this visit. Keep list controls in the existing memory,
// and only the editing mode (never dates, scope or free text) in the URL.
export function useAssignment() {
  const { params, memory, replaceQuery, localReturn } = useNavigation()
  const editing = parameter(params, 'create') === '1'
  useLayoutEffect(() => {
    if (!editing) return
    localReturn(true)
    window.scrollTo(0, 0)
    return () => localReturn(false)
  }, [editing, localReturn])

  function open() {
    memory.y = window.scrollY
    replaceQuery(q => q.set('create', '1'))
  }
  function close() {
    replaceQuery(q => q.delete('create'))
  }
  return { editing, open, close }
}
