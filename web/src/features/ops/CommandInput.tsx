import { useRef, useState } from 'react'
import { Button, Input, type InputRef } from 'antd'
import type { OpsCommand } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

// Only catalog and preset identifiers leave the browser. The host resolves
// both under the same policy version as the original command picker.
export default function CommandInput({ commands, submit, disabled, label = '快捷命令', action, quick = false }: {
  commands: OpsCommand[]; submit: (command: OpsCommand, preset: string) => void; disabled: boolean
  label?: string; action?: string; quick?: boolean
}) {
  const input = useRef<InputRef>(null)
  const [line, write] = useState('')
  const [history, remember] = useState<string[]>([])
  const [cursor, scroll] = useState(-1)
  const options = commands.flatMap(command => [
    { command, preset: '', value: command.id, description: command.description },
    ...command.presets.map(p => ({ command, preset: p.id, value: command.id + ' ' + p.id, description: p.label })),
  ])
  const match = options.find(o => o.value === line.trim())
  const candidates = line && !match ? options.filter(o => o.value.startsWith(line.trim()) || o.description.includes(line.trim())).slice(0, 6) : []
  function edit(next: string) { write(next); scroll(-1) }
  return <form className={s.stack} onSubmit={event => {
    event.preventDefault()
    if (!match || disabled) return
    remember([match.value, ...history.filter(v => v !== match.value)].slice(0, 20))
    edit('')
    submit(match.command, match.preset)
  }}>
    <div className={s.actions}>
      <Input ref={input} className={s.grow} aria-label={label} autoComplete="off" spellCheck={false} value={line}
        placeholder="命令标识 [参数组标识]" disabled={disabled} maxLength={161}
        onChange={event => edit(event.target.value)} onKeyDown={event => {
          if (event.nativeEvent.isComposing) {
            if (event.key === 'Enter') event.preventDefault()
            return
          }
          if (event.key === 'Escape' && line) { event.stopPropagation(); edit('') }
          if (event.key === 'Tab' && candidates.length === 1 && !event.shiftKey) {
            event.preventDefault()
            edit(candidates[0]!.value)
          }
          if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
            event.preventDefault()
            const next = Math.max(-1, Math.min(history.length - 1, cursor + (event.key === 'ArrowUp' ? 1 : -1)))
            scroll(next); write(history[next] ?? '')
          }
        }} />
      <Button htmlType="submit" type={quick ? 'primary' : 'default'} disabled={disabled || !match}>{action ?? (match && !match.command.readOnly ? '核对命令' : '发送命令')}</Button>
    </div>
    {quick && !!options.length && <div className={s.actions} role="group" aria-label="授权命令快捷填入">
      {options.slice(0, 8).map(o => <Button key={o.value} size="small" disabled={disabled}
        aria-label={'填入 ' + o.value} title={o.description} onClick={() => {
          edit(o.value); input.current?.focus({ cursor: 'end' })
        }}>{o.value}</Button>)}
      {options.length > 8 && <span className={s.muted}>共 {options.length} 项，可输入关键字筛选</span>}
    </div>}
    {match ? <span>{match.description} · {match.command.readOnly ? '只读查询' : '需要确认'} · {match.command.timeoutSeconds} 秒</span> :
      candidates.length ? <div className={s.actions}>{candidates.map(v =>
        <Button key={v.value} size="small" onClick={() => edit(v.value)}>{v.value} · {v.description}</Button>)}</div> :
      line ? <span className={s.problem}>请输入已授权的命令标识和可选预设，不能直接提交脚本或参数。</span> :
        <span className={s.muted}>回车{action ?? '发送'} · Tab 补全唯一匹配 · 上下键调取本页记录</span>}
  </form>
}
