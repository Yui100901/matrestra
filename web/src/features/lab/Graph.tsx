import { useEffect, useRef, useState } from 'react'
import { Button, Form, Input, InputNumber, Space } from 'antd'
import { BellOutlined, BranchesOutlined, CodeOutlined, MinusOutlined, PlusOutlined,
  PlayCircleOutlined, SendOutlined } from '@ant-design/icons'
import { PageHeader, Panel, Status } from '../../ui'
import type { LabProps } from './data'
import s from './Graph.module.css'

const icons = [PlayCircleOutlined, CodeOutlined, BranchesOutlined, SendOutlined, BellOutlined]
const wide = [[100, 110], [326, 110], [552, 110], [552, 355], [326, 355]] as const
const narrow = [[100, 60], [100, 172], [100, 284], [100, 396], [100, 508]] as const
const edges = [[0, 1], [1, 2], [2, 3], [2, 4]] as const

export default function Graph({ data, editable, dirty, save }: LabProps) {
  const [nodes, setNodes] = useState(data.nodes)
  const [selection, setSelection] = useState(1)
  const [zoom, setZoom] = useState(100)
  const [stacked, setStacked] = useState(true)
  const viewport = useRef<HTMLDivElement>(null)
  const node = nodes[selection]!
  const positions = stacked ? narrow : wide
  const width = stacked ? 200 : 652
  const height = stacked ? 568 : 464
  const changed = JSON.stringify(nodes) !== JSON.stringify(data.nodes)
  const invalid = (n: typeof node) => !n.name.trim() || !Number.isInteger(n.timeout) || n.timeout < 1 || n.timeout > 3600
  const error = nodes.find(invalid)

  useEffect(() => {
    const watch = new ResizeObserver(([entry]) => {
      if (entry) setStacked(entry.contentRect.width < 652)
    })
    watch.observe(viewport.current!)
    return () => watch.disconnect()
  }, [])

  function change(patch: Partial<typeof node>) {
    if (!editable) return
    const next = nodes.with(selection, { ...node, ...patch })
    setNodes(next)
    dirty(JSON.stringify(next) !== JSON.stringify(data.nodes))
  }
  return <>
    <PageHeader title="执行图" description="测试交付 · 5 个节点" actions={
      editable ? <Status tone={changed ? 'warning' : 'success'}>{changed ? '有未保存修改' : '已保存'}</Status>
        : <Status>只读访问</Status>} />
    <div className={s.columns}>
      <Panel title="交付流程" extra={
        <Space.Compact>
          <Button aria-label="缩小画布" icon={<MinusOutlined />} disabled={zoom <= 80} onClick={() => setZoom(zoom - 10)} />
          <Button aria-label="还原画布" onClick={() => setZoom(100)}>{zoom}%</Button>
          <Button aria-label="放大画布" icon={<PlusOutlined />} disabled={zoom >= 150} onClick={() => setZoom(zoom + 10)} />
        </Space.Compact>}>
        <div className={s.viewport} ref={viewport} role="region" aria-label="流程画布" tabIndex={0}>
          <div className={s.frame} style={{ width: width * zoom / 100, height: height * zoom / 100 }}>
            <div className={s.graph} style={{ width, height, transform: `scale(${zoom / 100})` }}>
              <svg width={width} height={height} aria-hidden="true">
                <defs>
                  <marker id="tip" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto">
                    <path d="M 0 0 L 10 5 L 0 10 z" fill="#758999" />
                  </marker>
                </defs>
                {edges.map(([a, b]) => {
                  const [x, y] = positions[a]
                  const [tx, ty] = positions[b]
                  const path = b === 4
                    ? stacked ? 'M 16 284 H 6 V 508 H 15' : 'M 552 144 V 232 H 326 V 319'
                    : y === ty ? `M ${x + 84} ${y} H ${tx - 86}` : `M ${x} ${y + 34} V ${ty - 36}`
                  return <path key={b} d={path} fill="none" stroke="#758999" strokeWidth="2"
                    strokeDasharray={b === 4 ? '5 3' : undefined} markerEnd="url(#tip)" />
                })}
              </svg>
              {nodes.map((n, i) => {
                const [x, y] = positions[i]!
                const Icon = icons[i]!
                return <button key={n.id} type="button" className={s.node} style={{ left: x - 84, top: y - 34 }}
                  aria-pressed={i === selection} onClick={() => setSelection(i)}>
                  <Icon /><span><strong>{n.name.trim() || '未命名'}</strong><small>{n.kind} · {n.timeout} 秒</small></span>
                </button>
              })}
            </div>
          </div>
        </div>
        <div className={s.legend}>实线为正常路径，虚线为异常通知</div>
      </Panel>
      <Panel title="节点属性" extra={<Status tone="success">{node.kind}</Status>}>
        <Form layout="vertical" component="div">
          <Form.Item label="节点名称" htmlFor="node-name" validateStatus={!node.name.trim() ? 'error' : undefined}
            help={!node.name.trim() ? '请填写节点名称' : undefined}>
            <Input id="node-name" maxLength={16} value={node.name} disabled={!editable}
              onChange={e => change({ name: e.target.value })} />
          </Form.Item>
          <Form.Item label="超时（秒）" htmlFor="timeout" help="允许 1 至 3600 秒"
            validateStatus={invalid(node) && node.name.trim() ? 'error' : undefined}>
            <InputNumber id="timeout" style={{ width: '100%' }} value={node.timeout} precision={0}
              disabled={!editable} onChange={value => change({ timeout: value ?? 0 })} />
          </Form.Item>
          {error && <p role="alert">请修正节点 {error.name || error.id} 的属性</p>}
          <Button style={{ marginTop: 16 }} block type="primary" data-probe="action" disabled={!editable || Boolean(error)}
            onClick={() => save({ ...data, nodes })}>保存执行图</Button>
          {changed && <Button block type="text" onClick={() => { setNodes(data.nodes); dirty(false) }}>取消修改</Button>}
        </Form>
      </Panel>
    </div>
  </>
}
