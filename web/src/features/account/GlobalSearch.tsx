import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Button, Modal } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { Destination } from '../../patterns/Navigation'
import { resourceTarget, searchKinds, statusLabel } from './searchDestinations'
import { findMenu } from './menuLayout'
import { pageSize, useResourceSearch } from './useResourceSearch'
import s from './GlobalSearch.module.css'

type Page = Destination & { keywords?: string[] }
type Props = { client: Client; links: Page[]; menu: (Page & { section: string; domain?: { label: string } })[]; navigate: (href: string, originY: number) => void }
type Choice = { name: string; href: string; label: string; icon: ReactNode; context?: string; id?: string; status?: string }

export default function GlobalSearch({ client, links, menu, navigate }: Props) {
  const [open, show] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const origin = useRef<HTMLElement | null>(null)
  const originY = useRef(0)
  const next = useRef('')
  const input = useRef<HTMLInputElement>(null)
  function start() {
    if (open || client.signal.aborted) return
    const active = document.activeElement
    // Layout and scroll anchoring can move the list behind the modal.
    // Back should restore the position the user saw when opening search.
    originY.current = window.scrollY
    origin.current = active instanceof HTMLElement && active !== document.body ? active : trigger.current
    next.current = ''
    show(true)
  }
  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (event.defaultPrevented || event.isComposing || event.altKey || event.shiftKey ||
          !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'k') return
      event.preventDefault()
      if (open) input.current?.focus()
      else start()
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  })
  return <>
    <Button ref={trigger} className={s.trigger} aria-label="全局搜索" aria-haspopup="dialog"
      aria-keyshortcuts="Control+k Meta+k" title="全局搜索 · Ctrl / ⌘ K"
      icon={<SearchOutlined aria-hidden="true" />} onClick={start}>
      <span className={s.caption}>全局搜索 <kbd>Ctrl / ⌘ K</kbd></span>
    </Button>
    <Modal open={open} width={640} title="全局搜索" footer={null} centered destroyOnHidden
      className={s.dialog} onCancel={() => show(false)} focusable={{ focusTriggerAfterClose: false }}
      afterOpenChange={visible => {
        if (visible) { input.current?.focus(); return }
        const href = next.current
        const y = originY.current
        next.current = ''
        const element = origin.current?.isConnected ? origin.current : trigger.current
        element?.focus({ preventScroll: true })
        if (href) queueMicrotask(() => { if (!client.signal.aborted && element?.isConnected) navigate(href, y) })
      }}>
      {open && <Picker client={client} links={links} menu={menu} input={input} pick={href => { next.current = href; show(false) }} />}
    </Modal>
  </>
}

function Picker({ client, links, menu, input, pick }: Omit<Props, 'navigate'> & {
  input: React.RefObject<HTMLInputElement | null>; pick: (href: string) => void
}) {
  const [text, change] = useState('')
  const [kind, filter] = useState('')
  const [offset, page] = useState(0)
  const [index, select] = useState(0)
  const [composing, compose] = useState(false)
  const list = useId()
  const kinds = searchKinds(links)
  const keyword = composing ? '' : text.trim()
  const remote = !!kinds.length && kind !== 'menu'
  const { data, error, loading, retry } = useResourceSearch(client, remote ? keyword : '', kind, offset)
  const matches = !keyword || kind && kind !== 'menu' || offset ? [] : findMenu(menu, keyword)
  const menuFirst = matches[0]?.rank === 0
  const menus: Choice[] = matches.map(({ link, title, href }) => ({
    name: title, href, icon: link.icon,
    label: link.domain && title !== link.domain.label ? link.domain.label : link.section || '功能',
  }))
  const results: Choice[] = (data?.items ?? []).flatMap(hit => {
    const link = resourceTarget(hit, links)
    if (!link) return []
    const context = [hit.catalog ? '资源目录' : '', hit.parent, hit.parentId].filter(Boolean).join(' · ')
    return [{ ...link, name: hit.name, context, id: hit.id, status: statusLabel(hit.status) }]
  })
  const choices = menuFirst ? [...menus, ...results] : [...results, ...menus]
  const selected = choices[index] && !loading ? list + '-' + index : undefined
  useEffect(() => {
    if (selected) document.getElementById(selected)?.scrollIntoView({ block: 'nearest' })
  }, [selected, keyword, offset, kind, data])
  function reset(to = 0) {
    select(0)
    page(to)
  }
  function group(title: string, items: Choice[], start: number) {
    if (!items.length) return null
    return <div role="group" aria-label={title}>
      <div className={s.heading}>{title}</div>
      {items.map((v, i) => {
        const id = list + '-' + (start + i)
        return <div id={id} role="option" key={v.href} aria-selected={selected === id}
          className={s.item} onMouseDown={event => event.preventDefault()} onClick={() => pick(v.href)}>
          <span className={s.icon} aria-hidden="true">{v.icon}</span>
          <div>
            <div className={s.summary}><strong>{v.name}</strong><span>{v.label}</span>{v.status && <span>{v.status}</span>}</div>
            {v.context && <div className={s.meta}>{v.context}</div>}
            {v.id && <code>{v.id}</code>}
          </div>
        </div>
      })}
    </div>
  }
  const partial = data && (data.partial || data.items.length !== results.length)
  return <div className={s.body}>
    <div className={s.controls}>
      <input ref={input} className={s.query} type="search" name="global-query" autoComplete="off"
        role="combobox" aria-label="查找资源和功能" aria-autocomplete="list" aria-expanded="true"
        aria-controls={list} aria-activedescendant={selected} placeholder={remote ? '名称、编号或功能' : '查找功能'}
        maxLength={128} value={text}
        onCompositionStart={() => compose(true)}
        onCompositionEnd={event => { change(event.currentTarget.value); compose(false); reset() }}
        onChange={event => { change(event.target.value); reset() }}
        onKeyDown={event => {
          if (event.nativeEvent.isComposing || composing) { event.stopPropagation(); return }
          if (event.key === 'Escape') { event.preventDefault(); pick(''); return }
          if (!choices.length || loading) return
          if (event.key === 'Enter') {
            event.preventDefault()
            if (choices[index]) pick(choices[index].href)
          } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault()
            select((index + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length)
          }
        }} />
      {!!kinds.length && <select aria-label="搜索类型" className={s.filter} value={kind}
        onChange={e => { filter(e.target.value); reset(); input.current?.focus() }}>
        <option value="">全部类型</option>
        <option value="menu">功能菜单</option>
        {kinds.map(k => <option value={k.id} key={k.id}>{k.label}</option>)}
      </select>}
    </div>
    <div role="status" className={s.status}>
      {!keyword ? composing ? '输入中…' : '输入关键词，使用 ↑ ↓ 选择，按回车打开。' :
        loading ? '正在查找资源…' : error || partial ?
          <>{error ?? '部分资源暂时无法查询，已保留可用结果。'}<Button size="small" onClick={() => { select(0); retry() }}>重试</Button></> :
        !choices.length ? '没有匹配结果，请调整关键词或类型。' :
          [data && '资源 ' + data.total + ' 项', !!menus.length && '功能 ' + menus.length + ' 项'].filter(Boolean).join(' · ')}
    </div>
    <div id={list} role="listbox" aria-label="搜索结果" aria-busy={loading} className={s.results}>
      {menuFirst && group('功能菜单', menus, 0)}
      {group('资源实例', results, menuFirst ? menus.length : 0)}
      {!menuFirst && group('功能菜单', menus, results.length)}
    </div>
    {data && (offset > 0 || data.total > pageSize) && <div className={s.pager}>
      <Button disabled={!offset} onClick={() => { reset(offset - pageSize); input.current?.focus() }}>上一页</Button>
      <span>{1 + offset / pageSize} / {Math.max(1, Math.ceil(data.total / pageSize))}</span>
      <Button disabled={offset + pageSize >= data.total} onClick={() => { reset(offset + pageSize); input.current?.focus() }}>下一页</Button>
    </div>}
  </div>
}
