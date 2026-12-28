import { Button } from 'antd'
import { CaretRightOutlined, RedoOutlined, StopOutlined } from '@ant-design/icons'
import type { ContainerItem } from '../../api/generated'

export default function ContainerControls({ item, busy, prepare }: {
  item: ContainerItem; busy: boolean; prepare: (item:ContainerItem, action:'start' | 'stop' | 'restart')=>void
}) {
  if (item.autoRemove) return null
  if (item.state==='running') return <>
    <Button aria-label="重启" icon={<RedoOutlined />} disabled={busy} onClick={()=>prepare(item,'restart')}>重启</Button>
    <Button aria-label="停止" icon={<StopOutlined />} danger disabled={busy} onClick={()=>prepare(item,'stop')}>停止</Button>
  </>
  return (item.state==='exited' || item.state==='created') ?
    <Button aria-label="启动" icon={<CaretRightOutlined />} disabled={busy} onClick={()=>prepare(item,'start')}>启动</Button> : null
}
