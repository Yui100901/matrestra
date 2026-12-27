import { useLayoutEffect, useRef, useState } from 'react'
import { Select, type GetRef } from 'antd'
import type { Account } from '../../api/generated'
import s from './account.module.css'

export default function SpacePicker({ account, checking, select }: {
  account: Account; checking: boolean; select: (id: string) => void
}) {
  const [open, setOpen] = useState(false)
  const picker = useRef<GetRef<typeof Select>>(null)
  const restore = useRef(false)

  // An access check makes the workspace inert and blurs its controls. Keep
  // the highlighted item only in this instance, never replay a selection.
  useLayoutEffect(() => {
    if (!checking || !open) {
      if (restore.current && open && document.activeElement === document.body) picker.current?.focus()
      restore.current = false
      return
    }
    restore.current = true
    const cancel = () => setOpen(false)
    function key(event: KeyboardEvent) {
      if (event.key === 'Escape' || event.key === 'Tab') cancel()
    }
    window.addEventListener('pointerdown', cancel, true)
    window.addEventListener('keydown', key, true)
    window.addEventListener('blur', cancel)
    return () => {
      window.removeEventListener('pointerdown', cancel, true)
      window.removeEventListener('keydown', key, true)
      window.removeEventListener('blur', cancel)
    }
  }, [checking, open])

  return <Select ref={picker} aria-label="切换空间" value={account.space.id} className={s.spaceSelect}
    options={account.spaces.map(space => ({ value: space.id, label: space.name + ' · ' + space.slug }))}
    getPopupContainer={trigger => trigger.parentElement!}
    styles={{ popup: { root: { visibility: checking ? 'hidden' : undefined } } }}
    open={open} onOpenChange={value => { if (!checking) setOpen(value) }}
    onChange={id => { if (!checking) select(id) }} />
}
