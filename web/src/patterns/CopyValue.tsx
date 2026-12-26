import { App, Button } from 'antd'
import { CopyOutlined } from '@ant-design/icons'

export default function CopyValue({ label, value, compact }: { label: string; value: string; compact?: boolean }) {
  const { message, modal } = App.useApp()
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      void message.success('已复制')
    } catch {
      modal.info({ title: '请手动复制', content: <code style={{ overflowWrap: 'anywhere', userSelect: 'all' }}>{value}</code> })
    }
  }
  return <Button type="link" aria-label={label} title={label} size={compact ? 'small' : 'middle'} icon={<CopyOutlined aria-hidden="true" />}
    onClick={() => void copy()}>{compact ? null : label}</Button>
}
