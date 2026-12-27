import { useMemo, useRef, useState } from 'react'
import { Alert, Button, Input, Modal, Tag } from 'antd'
import { UploadOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { Setting, SettingScope, VariableBatch as Batch, VariableEdit, VariablePreview } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import { layer, sameScope } from './SettingScopePicker'
import { dotenvLimit, formatDotenv, readDotenv, variableProblem } from './dotenv'
import s from '../../patterns/Fields.module.css'

export type BatchMode = 'import' | 'edit' | Setting

type Props = {
  scope: SettingScope; client: Client; label: string; values: Setting[]; mode: BatchMode
  close: (notice?: string) => void
}

function changes(mode: BatchMode, text: string, scope: SettingScope, values: Setting[]) {
  const items: VariableEdit[] = []
  let issue = ''
  if (typeof mode === 'object') {
    items.push({ name: mode.name, kind: mode.kind, value: '', remove: true, base: { id: mode.id, version: mode.version } })
  } else {
    try {
      const previous = new Map(values.map(v => [v.name, v]))
      const inputs = readDotenv(text)
      let count = values.filter(v => sameScope(scope, v)).length
      for (const [name, { value, line }] of inputs) {
        const old = previous.get(name)
        const direct = old && sameScope(scope, old)
        if (direct && old.value === value) continue
        const kind = old?.kind || 'text'
        const message = variableProblem(name, value, kind)
        if (message) throw new Error('第 ' + line + ' 行' + message)
        if (!direct) count++
        items.push({ name, kind, value, base: { id: old?.id || '', version: old?.version || 0 } })
      }
      if (count > 128) throw new Error('当前范围最多保存 128 个变量，请减少变量数。')
    } catch (e) { issue = (e as Error).message }
  }
  return { items, issue }
}

export default function VariableBatch({ scope, client, label, values, mode, close }: Props) {
  const remove = typeof mode === 'object'
  const title = remove ? '移除变量 ' + mode.name : mode === 'import' ? '导入 .env' : '批量编辑'
  const [initial] = useState(() => mode === 'edit' ? formatDotenv(values.filter(v => sameScope(scope, v))) : '')
  const [text, set] = useState(initial)
  const [reason, describe] = useState('')
  const [problem, warn] = useState('')
  const [reading, wait] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const [plan, preview] = useState<VariablePreview>()
  const { error, clear, busy, run } = useAction()
  const { items, issue } = useMemo(() => changes(mode, text, scope, values), [mode, text, scope, values])
  const batch: Batch = { ...scope, items, change: reason.trim() || (remove ? '移除变量' : title) }
  const dirty = !!reason || text !== initial
  const discard = useDraft(dirty)
  async function load(file: File) {
    clear()
    warn('')
    wait(true)
    try {
      if (file.size > dotenvLimit) throw new Error()
      const bytes = await file.arrayBuffer()
      set(new TextDecoder('utf-8', { fatal: true }).decode(bytes))
    } catch { warn('无法读取文件，请选择 768 KiB 以内的 UTF-8 文本。') }
    finally { wait(false) }
  }
  if (plan) return <Sensitive client={client} title={remove ? '移除变量' : '确认变量变更'}
    danger="未覆盖这些变量的下级范围将继承新值。已固定的版本保持不变。"
    close={() => preview(undefined)} acknowledge={() => client.call('variableReview', { batch, stamp: plan.stamp })}
    submit={async token => {
      await client.call('variableApply', { batch, token })
      close(remove ? '已移除 ' + mode.name : '已保存 ' + items.length + ' 个变量')
    }}>
    <strong>{label} · {items.length} 项</strong>
    {items.map((item, i) => {
      const v = plan.impacts[i]!, old = v.before
      const op = remove ? '移除' : !old ? '新增' : sameScope(scope, old) ? '修改' : '覆盖'
      return <div key={item.name} className={s.row}>
        <div className={s.grow}>
          <Tag>{op}</Tag><strong>{item.name}</strong>
          {old && <div className={s.wrap}>原值　{layer(old)} · v{old.version} · {old.value || '（空）'}</div>}
          {remove ? <div className={s.wrap}>{v.fallback ?
            '恢复继承　' + layer(v.fallback) + ' · ' + (v.fallback.value || '（空）') : '移除后本范围无可见值'}</div> :
            <div className={s.wrap}>新值　{layer(scope)} · v{v.version} · {item.value || '（空）'}</div>}
          {!remove && old?.source && sameScope(scope, old) && <div>原固定引用将改为直接取值。</div>}
          {!!v.inheriting.length && <details><summary>影响 {v.inheriting.length}{v.more ? '+' : ''} 个可见范围</summary>
            {v.inheriting.map(name => <div key={name}>{name}</div>)}</details>}
          {!!v.users.length && <span className={s.muted}>有 {v.users.length} 处固定引用继续使用旧版本。</span>}
        </div>
      </div>
    })}
  </Sensitive>
  return <Modal open width={680} title={title + ' · ' + label} cancelText="取消" okText="预览变更"
    confirmLoading={busy} okButtonProps={{ disabled: reading || !!problem || !!issue || !items.length }}
    onCancel={() => { if (!busy && !reading) { if (dirty) discard(() => close()); else close() } }}
    onOk={() => void run(async () => preview(await client.call('variablePreview', batch)))}>
    <div className={s.stack} inert={busy || reading}>
      {remove ? <div>只移除当前范围的值。有上级同名变量时将恢复继承。</div> : <>
        <div className={s.muted}>每行一个 KEY=VALUE，支持注释、引号和 export。新变量按文本保存，未填写的已有变量保持不变。请勿输入密码或令牌。</div>
        <div className={s.actions}>
          <input type="file" ref={input} hidden aria-label="选择 .env 文件" onChange={e => {
            const file = e.target.files?.[0]
            e.target.value = ''
            if (file) void load(file)
          }} />
          <Button loading={reading} icon={<UploadOutlined />} onClick={() => input.current?.click()}>选择文件</Button>
          <span className={s.muted}>选择 UTF-8 文件替换下方草稿，或直接粘贴。</span>
        </div>
        <Input.TextArea spellCheck={false} autoComplete="off" rows={10} aria-label=".env 内容" value={text}
          placeholder={'NODE_ENV=production\nPORT=8080'} style={{ fontFamily: 'monospace' }}
          onChange={e => { clear(); warn(''); set(e.target.value) }} />
        {problem || issue ? <Alert type="error" title={problem || issue} /> :
          <div role="status">待保存 {items.length} 个变量</div>}
      </>}
      <label className={s.field}>变更说明（选填）<Input value={reason} placeholder={batch.change} maxLength={160} onChange={e => describe(e.target.value)} /></label>
      {error && <Alert type="error" title={error + '。本次变更未确认，请核对原值、权限及变量类型。'} />}
    </div>
  </Modal>
}
