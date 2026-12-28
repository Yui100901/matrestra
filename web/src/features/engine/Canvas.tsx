import { Fragment, useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from 'react'
import type { KeyboardEvent, PointerEvent } from 'react'
import { Button, Tooltip } from 'antd'
import { ApartmentOutlined, BranchesOutlined, CheckOutlined, ClockCircleOutlined, CodeOutlined, DeploymentUnitOutlined, ExclamationCircleOutlined, ForkOutlined, MinusOutlined, PlusOutlined, PlayCircleOutlined } from '@ant-design/icons'
import type { GraphDraft, GraphNode, StepSpec } from '../../api/generated'
import { coord, specFor, title } from './model'
import { portSelection } from './connections'
import type { Connection } from './connections'
import Wires from './Wires'
import { runStatus } from '../../patterns/runStatus'
import c from './Editor.module.css'

type View = { x: number; y: number; zoom: number }
type Drag = { pointer: number; x: number; y: number; view: View; node?: GraphNode }
// Leave clear space for the zoom controls when fitting or centering a node.
const drawingHeight = (el: HTMLElement) => Math.max(1, el.clientHeight - 70)
const defaultView = { x: 32, y: 48, zoom: 1 }
const zoomAt = (view: View, x: number, y: number, by: number) => {
  const zoom = Math.max(Math.min(.2, view.zoom), Math.min(2, view.zoom * by))
  return { x: x - (x - view.x) * zoom / view.zoom, y: y - (y - view.y) * zoom / view.zoom, zoom }
}
function icon(type: string) {
  switch (type) {
    case 'engine.start': return <PlayCircleOutlined />
    case 'engine.end': return <CheckOutlined />
    case 'engine.branch': case 'engine.switch': return <BranchesOutlined />
    case 'engine.wait': return <ClockCircleOutlined />
    case 'delivery.shell': return <CodeOutlined />
    case 'delivery.deploy': return <DeploymentUnitOutlined />
    case 'engine.call': return <ForkOutlined />
    default: return <ApartmentOutlined />
  }
}
type Props = {
  draft: GraphDraft; catalog: StepSpec[]; selected?: string; choose?: (id: string) => void
  marked?: Set<string>; toggle?: (id: string) => void
  states?: ReadonlyMap<string, string>
  update?: (node: GraphNode) => void; invalid?: Set<string>; fitKey?: number
  wire?: Connection; selectWire?: (selection?: Connection) => void; deleteWire?: () => void
}
export default function Canvas({ draft, catalog, selected, choose, update, invalid, fitKey, marked, toggle, states, wire, selectWire, deleteWire }: Props) {
  const root = useRef<HTMLDivElement>(null)
  const drag = useRef<Drag | null>(null)
  const [view, pan] = useState<View>(defaultView)
  const [moving, position] = useState<GraphNode>()
  const pending = wire && (!wire.from || !wire.to)
  const measured = useRef({ width: 0, height: 0 })
  const nodes = new Map(draft.nodes.map(n => [n.id, moving?.id === n.id ? moving : n]))
  function fit() {
    const el = root.current
    if (!el || !el.clientWidth || !el.clientHeight) return
    measured.current = { width: el.clientWidth, height: drawingHeight(el) }
    if (!draft.nodes.length) { pan(defaultView); return }
    const xs = draft.nodes.map(n => n.x), ys = draft.nodes.map(n => n.y)
    const left = Math.min(...xs), top = Math.min(...ys)
    const width = Math.max(...xs) - left + 184, height = Math.max(...ys) - top + 84
    // A large saved layout can require less than the manual zoom floor.
    // Fit the entire graph first, then zoom smoothly from that scale.
    const zoom = Math.min(1, Math.max(1, el.clientWidth - 44) / width, Math.max(1, drawingHeight(el) - 44) / height)
    pan({ x: (el.clientWidth - width * zoom) / 2 - left * zoom, y: (drawingHeight(el) - height * zoom) / 2 - top * zoom, zoom })
  }
  // Suspense can temporarily hide the editor. Never use its zero size as
  // a pan origin or translate a freshly fitted view a second time on reveal.
  useLayoutEffect(fit, [fitKey, draft.nodes.length > 0])
  const resize = useEffectEvent(() => {
    const el = root.current
    if (!el || !el.clientWidth || !el.clientHeight) return
    const last = measured.current
    if (el.clientWidth !== last.width) return fit()
    // A status message can change the height without changing the layout.
    // Keep the current pan/zoom and the same point under the center.
    const height = drawingHeight(el)
    const dy = (height - last.height) / 2
    if (dy) {
      measured.current = { width: last.width, height }
      pan(v => ({ ...v, y: v.y + dy }))
    }
  })
  useEffect(() => {
    const el = root.current
    if (!el) return
    function wheel(e: WheelEvent) {
      e.preventDefault()
      const rect = el!.getBoundingClientRect()
      const d = e.deltaMode === 1 ? 18 : 1
      pan(v => e.ctrlKey || e.metaKey ? zoomAt(v, e.clientX - rect.left, e.clientY - rect.top, Math.exp(-e.deltaY * .003)) :
        { ...v, x: v.x - d * (e.shiftKey ? e.deltaY : e.deltaX), y: v.y - (e.shiftKey ? 0 : d * e.deltaY) })
    }
    const observer = new ResizeObserver(() => resize())
    observer.observe(el)
    el.addEventListener('wheel', wheel, { passive: false })
    return () => { observer.disconnect(); el.removeEventListener('wheel', wheel) }
  }, [])
  function zoom(by: number) {
    const el = root.current
    if (el) pan(v => zoomAt(v, el.clientWidth / 2, drawingHeight(el) / 2, by))
  }
  function down(e: PointerEvent, node?: GraphNode) {
    if (!e.isPrimary || e.button !== 0) return
    e.stopPropagation()
    if (node) choose?.(node.id)
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = { x: e.clientX, y: e.clientY, view, pointer: e.pointerId, node: update ? node : undefined }
  }
  function move(e: PointerEvent, done = false) {
    const d = drag.current
    if (!d || d.pointer !== e.pointerId) return
    const dx = e.clientX - d.x, dy = e.clientY - d.y
    if (d.node) {
      const n = { ...d.node, x: coord(d.node.x + dx / d.view.zoom), y: coord(d.node.y + dy / d.view.zoom) }
      if (!done) position(n)
      else if (n.x !== d.node.x || n.y !== d.node.y) update?.(n)
    } else {
      pan({ ...d.view, x: d.view.x + dx, y: d.view.y + dy })
      if (done && wire && Math.hypot(dx, dy) < 3) selectWire?.()
    }
    if (done) cancel()
  }
  function cancel() { drag.current = null; position(undefined) }
  function keys(e: KeyboardEvent, n?: GraphNode) {
    if (e.key === 'Delete' && deleteWire && (e.target === root.current || (e.target as Element).closest('g[aria-pressed=true]'))) {
      e.preventDefault(); e.stopPropagation(); deleteWire()
      root.current?.focus({ preventScroll: true })
      return
    }
    if (!e.key.startsWith('Arrow')) return
    e.stopPropagation()
    e.preventDefault()
    const step = e.shiftKey ? 40 : 10
    const dx = e.key === 'ArrowRight' ? step : e.key === 'ArrowLeft' ? -step : 0
    const dy = e.key === 'ArrowDown' ? step : e.key === 'ArrowUp' ? -step : 0
    if (n && update) { choose?.(n.id); update({ ...n, x: coord(n.x + dx), y: coord(n.y + dy) }) }
    else pan(v => ({ ...v, x: v.x - dx, y: v.y - dy }))
  }
  function reveal(n: GraphNode) {
    const el = root.current
    if (!el || drag.current) return
    const x = n.x * view.zoom + view.x, y = n.y * view.zoom + view.y
    if (x < 8 || x + 184 * view.zoom > el.clientWidth - 8 || y < 8 || y + 84 * view.zoom > drawingHeight(el) - 8) {
      pan({ ...view, x: el.clientWidth / 2 - (n.x + 92) * view.zoom, y: drawingHeight(el) / 2 - (n.y + 42) * view.zoom })
    }
  }
  useLayoutEffect(() => {
    const n = selected && nodes.get(selected)
    if (n) reveal(n)
  }, [selected])
  function port(n: GraphNode, side: 'from' | 'to') {
    if (!selectWire) return null
    const output = side === 'from'
    const label = (output ? '出口 ' : '入口 ') + n.id
    const left = n.x + (output ? 184 : 0), top = n.y + 42
    return <button type="button" className={c.port} data-port={side} aria-label={label} title={label}
      aria-pressed={!wire?.edge && wire?.[side] === n.id} data-ready={!!pending && !wire?.[side]}
      style={{ left, top }} onPointerDown={e => e.stopPropagation()}
      onFocus={e => {
        const el = root.current
        if (!el || !e.currentTarget.matches(':focus-visible')) return
        // A port can be reachable even when its node is partly offscreen.
        // Do not move the other endpoint out from under the pointer.
        const x = left * view.zoom + view.x, y = top * view.zoom + view.y
        if (x < 8 || x > el.clientWidth - 8 || y < 8 || y > drawingHeight(el) - 8) reveal(n)
      }}
      onClick={() => selectWire(portSelection(wire, side, n.id))} />
  }
  return <div className={c.canvas}>
    <div className={c.zoom} role="group" aria-label="画布缩放">
      <Button aria-label="缩小画布" icon={<MinusOutlined />} disabled={view.zoom <= .2} onClick={() => zoom(1 / 1.2)} />
      <span className={c.ratio}>{view.zoom < .01 ? '<1' : Math.round(view.zoom * 100)}%</span>
      <Button aria-label="放大画布" icon={<PlusOutlined />} disabled={view.zoom >= 2} onClick={() => zoom(1.2)} />
      <Button onClick={fit}>适应画布</Button>
    </div>
    <Tooltip title={'滚轮或拖动空白处平移，Ctrl + 滚轮缩放。' + (update ? '节点可拖动或用方向键移动。点击出口与入口连线，Esc 取消。' : '')}>
      <span className={c.count} tabIndex={0}>{nodes.size} 个节点 · {draft.edges.length} 条连线</span>
    </Tooltip>
    <div ref={root} tabIndex={0} role="region" aria-label="执行图画布" className={c.surface}
      style={{ backgroundSize: Math.max(4, 20 * view.zoom) + 'px ' + Math.max(4, 20 * view.zoom) + 'px', backgroundPosition: view.x + 'px ' + view.y + 'px' }}
      onPointerDown={e => down(e)} onPointerMove={e => move(e)} onPointerUp={e => move(e, true)} onPointerCancel={cancel}
      onKeyDown={e => keys(e)}>
      {!nodes.size && !update && <div className={c.placeholder}>此执行图暂无节点。</div>}
      <div className={c.layer} style={{ transform: 'translate(' + view.x + 'px,' + view.y + 'px) scale(' + view.zoom + ')' }}>
        <Wires edges={draft.edges} nodes={nodes} selected={selected} wire={wire} selectWire={selectWire} surface={root} />
        {Array.from(nodes.values()).map(n => {
          const status = states?.get(n.id)
          const error = states ? ['failed', 'review', 'timeout'].includes(status ?? '') : invalid?.has(n.id) || !specFor(n, catalog)
          return <Fragment key={n.id}>
            <button type="button" className={c.node} data-ports={!!selectWire} style={{ left: n.x, top: n.y }}
              aria-label={(states ? '运行节点 ' : '节点 ') + n.id} aria-pressed={marked ? marked.has(n.id) : n.id === selected}
              data-kind={n.type} data-error={!!error} data-status={status}
              onPointerDown={e => down(e, n)} onClick={() => toggle ? toggle(n.id) : choose?.(n.id)} onFocus={() => reveal(n)} onKeyDown={e => keys(e, n)}>
              <span className={c.icon}>{error ? <ExclamationCircleOutlined /> : icon(n.type)}</span>
              <strong>{title(n, catalog)}</strong><small>{states ? (status ? runStatus(status) : '未执行') + ' · ' + n.id :
                n.id + ' · v' + n.version + (n.type === 'engine.start' && !n.sources?.length ? ' · 暂停' : '')}</small>
            </button>
            {n.type !== 'engine.start' && port(n, 'to')}
            {n.type !== 'engine.end' && port(n, 'from')}
          </Fragment>
        })}
      </div>
    </div>
  </div>
}
