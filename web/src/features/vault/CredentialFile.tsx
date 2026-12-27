import { useLayoutEffect, useRef, useState } from 'react'
import { Alert, Button } from 'antd'
import s from '../../patterns/Fields.module.css'

export const maxBytes = 16384

// Only the text goes to the vault. Clear the native file selection immediately,
// and ignore a read if the operator changed files, switched modes or left.
export default function CredentialFile({ disabled, onValue }: { disabled: boolean; onValue: (value: string) => void }) {
  const input = useRef<HTMLInputElement>(null)
  const sequence = useRef(0)
  const [status, report] = useState('')
  const [error, fail] = useState('')
  useLayoutEffect(() => () => { sequence.current++ }, [])

  function reset() {
    sequence.current++
    onValue('')
    report('')
    fail('')
  }

  async function read(file?: File) {
    reset()
    if (!file) return
    const current = sequence.current
    if (file.size < 1 || file.size > maxBytes) {
      fail('请选择 1 至 16384 字节的 UTF-8 纯文本文件。')
      return
    }
    report('正在本地读取凭据文件…')
    let data: Uint8Array | undefined
    try {
      data = new Uint8Array(await file.arrayBuffer())
      if (current !== sequence.current) return
      if (data.byteLength !== file.size) throw new Error()
      // Retain all bytes, including a leading BOM and line separators.
      const value = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(data)
      onValue(value)
      report('已读取 ' + data.byteLength + ' 字节。仅提交内容，保留原有换行。')
    } catch {
      if (current !== sequence.current) return
      report('')
      fail('无法读取凭据，请检查文件是否可读且为有效的 UTF-8 纯文本。')
    } finally { data?.fill(0) }
  }

  return <div className={s.stack}>
    <div className={s.note}>请选择本地 UTF-8 纯文本文件，最多 16384 字节。请先确认文件内容，文件名不会上传。</div>
    <input ref={input} type="file" aria-label="本地凭据文件" hidden autoComplete="off" disabled={disabled}
      onChange={event => {
        const file = event.currentTarget.files?.[0]
        event.currentTarget.value = ''
        void read(file)
      }} />
    <div><Button disabled={disabled} onClick={() => { reset(); input.current?.click() }}>选择凭据文件</Button></div>
    {status && <div role="status">{status}</div>}
    {error && <Alert type="error" showIcon title={error} />}
  </div>
}
