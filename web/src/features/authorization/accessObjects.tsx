import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Button, Select } from 'antd'
import type { Account, PermissionTarget, Scope } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { businessWords } from '../../patterns/businessWords'
import { matchesSearch, nameTerms } from '../../patterns/search'
import { describe } from '../account/moduleGuide'
import { type Directory, objectScope, scopeName } from './shared'
import { dimensions, scopeKey } from './scopeLabels'
import s from './access.module.css'

export function listOwner(account: Account, canWrite: boolean) {
  if (!account.viewKey) return ''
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

// A picker selects a whole tuple, sometimes shared by several providers.
// Replacing a target at the same tuple invalidates that explicit choice.
export function scopeBasis(targets: PermissionTarget[], scope: Scope) {
  const key = scopeKey(scope)
  const selected = targets.filter(t => scopeKey(t.scope) === key).map(t => [t.module, t.id, t.revision])
  return JSON.stringify([key, selected.sort()])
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
  const choices = targets.map(option)
  const names = new Map<string, number>()
  for (const { label } of choices) names.set(label, (names.get(label) ?? 0) + 1)
  choices.forEach((item, i) => {
    if (names.get(item.label)! > 1) item.label += ' · ' + targets[i]!.id
  })
  return <label className={s.label}>{label}
    <Select allowClear disabled={disabled} aria-label={label} placeholder="设备名、模块或完整范围"
      showSearch={{ filterOption: (q, v) => matchesSearch(q, ...(v?.words ?? [])) }}
      value={value && key(value)} options={choices}
      optionRender={v => <span className={s.scopeOption}>{v.label}</span>}
      onChange={id => {
        const next = targets.find(t => key(t) === id)
        select({ module: next?.module ?? '', target: next?.id ?? '' })
      }} />
  </label>
}

// Rechecking must not blur an active search. Keep just the local input,
// never a selected label or choices from the previous directory.
export function AssignmentSelect({ state, label, placeholder, value, options, disabled, onChange }: {
  state: Directory['state']; label: string; placeholder: string; value?: string; disabled?: boolean
  options: { value: string; label: string }[]; onChange: (id: string) => void
}) {
  const [focused, setFocused] = useState(false)
  const ready = state === 'ready'
  const searchable = ready || focused && state === 'checking'
  return <label className={s.label} onKeyDownCapture={e => {
    // Enter on an empty Select would close the search and discard its text.
    if (!ready && e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      e.stopPropagation()
    }
  }}>{label}
    <Select aria-label={label} placeholder={placeholder} showSearch={{ optionFilterProp: 'label' }}
      disabled={disabled || !searchable}
      onFocus={() => setFocused(true)} onBlur={() => setFocused(false)}
      notFoundContent={ready ? undefined : '正在核对权限目录…'}
      value={ready ? value : undefined} options={ready ? options : []}
      onChange={id => { if (ready && !disabled) onChange(id) }} />
  </label>
}

// Only an available, untargeted action on this list can stay active
// during a check. A return from the editor mounts a new button, which
// must wait for its own successful read before receiving focus.
export function AssignmentButton({ state, blank, disabled, icon, onClick, children }: {
  state: Directory['state']; blank: boolean; disabled: boolean; icon?: ReactNode; onClick: () => void; children: string
}) {
  const [available, setAvailable] = useState(false)
  useLayoutEffect(() => {
    if (state !== 'checking') setAvailable(state === 'ready' && blank && !disabled)
  }, [state, blank, disabled])
  const enabled = state === 'ready' || state === 'checking' && blank && available
  return <Button id="start-assignment" type="primary" icon={icon} disabled={disabled || !enabled}
    onClick={onClick}>{children}</Button>
}

// The form occupies this visit. Keep list controls in the existing memory,
// and only the editing mode (never dates, scope or free text) in the URL.
export function useAssignment(state: Directory['state'] | undefined) {
  const { params, memory, replaceQuery, localReturn } = useNavigation()
  const editing = parameter(params, 'create') === '1'
  const added = useRef<string[]>([])
  const returning = useRef(false)
  useLayoutEffect(() => {
    if (!editing) return
    localReturn(true)
    window.scrollTo(0, 0)
    return () => localReturn(false)
  }, [editing, localReturn])

  // The list may still be masked or the action disabled when the form
  // closes. Restore once, in the layout pass that renders the checked list.
  useLayoutEffect(() => {
    if (editing || !returning.current) return
    function stop() { returning.current = false }
    if (state !== 'checking') {
      stop()
      if (state === 'ready' && document.activeElement === document.body) {
        document.getElementById('start-assignment')?.focus({ preventScroll: true })
      }
      return
    }
    // A new interaction during the read takes precedence over restoration.
    const events = ['focusin', 'pointerdown', 'keydown', 'wheel', 'touchstart']
    for (const event of events) window.addEventListener(event, stop, { capture: true, passive: true })
    return () => { for (const event of events) window.removeEventListener(event, stop, true) }
  }, [editing, state])

  function open(selection?: Record<string, string>) {
    memory.y = window.scrollY
    replaceQuery(q => {
      q.set('create', '1')
      added.current = []
      if (selection) for (const [key, value] of Object.entries(selection)) {
        if (!value || q.has(key)) continue
        added.current.push(key)
        q.set(key, value)
      }
    })
  }
  function close() {
    returning.current = true
    replaceQuery(q => {
      q.delete('create')
      for (const key of added.current) q.delete(key)
    })
  }
  return { editing, open, close }
}
