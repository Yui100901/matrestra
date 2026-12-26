import { App, Button } from 'antd'
import { CopyOutlined } from '@ant-design/icons'

export default function CopyValue({ label, value }: { label: string; value: string }) {
  const { message } = App.useApp()
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      void message.success('已复制')
    } catch {
      void message.warning('浏览器无法写入剪贴板，请选中完整内容手动复制。')
    }
  }
  return <Button type="link" icon={<CopyOutlined aria-hidden="true" />} onClick={() => void copy()}>{label}</Button>
}
