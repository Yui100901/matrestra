import { useEffect, useId, useRef, useState } from 'react'
import type { RefObject } from 'react'
import type { GraphEdge, GraphNode } from '../../api/generated'
import { conditionName } from './connections'
import type { Connection } from './connections'
import c from './Editor.module.css'

type Point = { x: number; y: number }
const outlet = (n: GraphNode) => ({ x: n.x + 190, y: n.y + 42 })
const inlet = (n: GraphNode) => ({ x: n.x - 6, y: n.y + 42 })

function route({ x, y }: Point, { x: u, y: v }: Point, lane = 0, count = 1) {
  const cx = (x + u) / 2, cy = (y + v) / 2
  const start = 'M' + x + ' ' + y
  if (Math.abs(u - x) < 22 && Math.abs(y - v) > 14 && count === 1) {
    return { path: start + ' L' + u + ' ' + v, cx, cy }
  }
  if (u < x) {
    const bottom = Math.max(y, v) + 72 + lane * 28
    return { path: start + ' h24 V' + bottom + ' H' + (u - 26) + ' V' + v + ' H' + u, cx, cy: bottom }
  }
  // Distinct conditions may connect the same two nodes. Fan their curves
  // out symmetrically so each remains selectable, even without a label.
  const offset = (lane - (count - 1) / 2) * 32
  const t = Math.max(20, (u - x) / 2)
  const path = start + ' C' + (x + t) + ' ' + (y + offset * 4 / 3) + ' ' + (u - t) + ' ' + (v + offset * 4 / 3) + ' ' + u + ' ' + v
  return { path, cx, cy: cy + offset }
}

type Surface = RefObject<HTMLDivElement | null>

// Only this temporary path follows pointer movement. Do not rebuild every
// node, port and saved path on each mouse move in a large graph.
function Preview({ from, to, surface }: { from?: GraphNode; to?: GraphNode; surface: Surface }) {
  const path = useRef<SVGPathElement>(null)
  const [pointer, point] = useState<Point>()
  useEffect(() => {
    const root = surface.current
    if (!root || from && to) return
    const clear = () => point(undefined)
    function move(e: PointerEvent) {
      if (e.buttons || e.pointerType === 'touch') return clear()
      const matrix = path.current?.getScreenCTM()
      if (matrix) point(new DOMPoint(e.clientX, e.clientY).matrixTransform(matrix.inverse()))
    }
    root.addEventListener('pointermove', move)
    root.addEventListener('pointerleave', clear)
    return () => {
      root.removeEventListener('pointermove', move)
      root.removeEventListener('pointerleave', clear)
    }
  }, [surface, from, to])
  const start = from ? outlet(from) : pointer, end = to ? inlet(to) : pointer
  return <path ref={path} d={start && end ? route(start, end).path : undefined}
    className={c.preview} fill="none" vectorEffect="non-scaling-stroke" />
}

export default function Wires({ edges, nodes, selected, wire, selectWire, surface }: {
  edges: GraphEdge[]; nodes: Map<string, GraphNode>; selected?: string; wire?: Connection
  selectWire?: (selection?: Connection) => void; surface: Surface
}) {
  const marker = useId()
  const groups = new Map<string, GraphEdge[]>()
  for (const edge of edges) {
    const key = JSON.stringify([edge.from, edge.to])
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key)!.push(edge)
  }
  const from = wire && nodes.get(wire.from), to = wire && nodes.get(wire.to)
  return <svg className={c.wires} aria-hidden={!selectWire}>
    <defs>
      {[marker, marker + '-active'].map(id => <marker key={id} id={id} markerWidth="9" markerHeight="9"
        markerUnits="userSpaceOnUse" refX="8" refY="4.5" orient="auto">
        <path d="M0,0 L9,4.5 L0,9 z" fill={id === marker ? 'currentColor' : 'var(--accent)'} />
      </marker>)}
    </defs>
    {edges.map((edge, i) => {
      const a = nodes.get(edge.from), b = nodes.get(edge.to)
      if (!a || !b) return null
      const siblings = groups.get(JSON.stringify([edge.from, edge.to]))!
      const { path, cx, cy } = route(outlet(a), inlet(b), siblings.indexOf(edge), siblings.length)
      const active = wire?.edge === edge
      const label = conditionName(a, edge.when)
      const pick = () => selectWire?.({ from: edge.from, to: edge.to, edge })
      const name = '连线 ' + edge.from + ' → ' + edge.to + ' · ' + label
      return <g key={i} className={c.wire} data-highlight={active || edge.from === selected}
        {...selectWire && {
          role: 'button', tabIndex: 0, 'aria-label': name, 'aria-pressed': active,
          onPointerDown: e => { e.stopPropagation(); e.currentTarget.focus({ preventScroll: true }) },
          onClick: pick,
          onKeyDown: e => {
            if (e.key !== 'Enter' && e.key !== ' ') return
            e.preventDefault(); e.stopPropagation(); pick()
          },
        }}>
        {selectWire && <>
          <path d={path} className={c.hit} vectorEffect="non-scaling-stroke"><title>{name}</title></path>
          {/* A straight horizontal path has a zero-height accessibility box. */}
          <circle cx={cx} cy={cy} r="9" fill="transparent" pointerEvents="all" cursor="pointer"><title>{name}</title></circle>
        </>}
        <path d={path} className={c.line} fill="none" markerEnd={'url(#' + marker + (active || edge.from === selected ? '-active' : '') + ')'} />
        {edge.when && <text x={cx} y={cy - 8} textAnchor="middle">
          <title>{name}</title>{Array.from(label).length > 12 ? Array.from(label).slice(0, 11).join('') + '…' : label}
        </text>}
      </g>
    })}
    {wire && !wire.edge && wire.from !== wire.to && <Preview key={JSON.stringify([wire.from, wire.to])}
      surface={surface} from={from} to={to} />}
  </svg>
}
