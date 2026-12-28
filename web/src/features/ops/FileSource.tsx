import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { OpsDetail } from '../../api/generated'
import CopyValue from '../../patterns/CopyValue'
import { fileExclusions, fileProblem, lineChanges } from './fileChanges'
import s from '../../patterns/Fields.module.css'

const limit = 16384
export const validContent = (content: string) => !content.includes('\0') && new TextEncoder().encode(content).length <= limit

export function LocalFile({ content, update }: { content: string; update: (content: string) => void }) {
  const [error, report] = useState('')
  const [filename, identify] = useState('')
  const [loading, wait] = useState(false)
  const mounted = useRef(false)
  const latest = useRef(update)
  latest.current = update
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  async function read(file: File) {
    report('')
    identify('')
    if (file.size > limit) { report('文件超过 16 KiB，请选择较小的配置文件。'); return }
    wait(true)
    try {
      const value = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(await file.arrayBuffer())
      if (!mounted.current) return
      if (!validContent(value)) throw new Error('invalid')
      latest.current(value)
      identify(file.name)
    } catch {
      if (mounted.current) report('无法读取，请选择 UTF-8 编码的文本文件。')
    } finally {
      if (mounted.current) wait(false)
    }
  }
  return <>
    <label className={s.field}>从本地导入（可选）
      <input type="file" aria-label="导入配置文件" disabled={loading} onChange={e => {
        const file = e.target.files?.[0]
        e.target.value = ''
        if (file) void read(file)
      }} />
    </label>
    {error && <Alert type="error" title={error} />}
    {filename && <div className={s.code}>已导入 {filename}</div>}
    <label className={s.field}>新文件内容<Input.TextArea aria-label="新文件内容" disabled={loading} rows={7} value={content}
      placeholder="仅限非敏感文本，空内容将清空文件。" onChange={e => { identify(''); update(e.target.value) }} /></label>
    <div className={validContent(content) ? s.muted : s.problem}>
      当前 {new TextEncoder().encode(content).length} / {limit} 字节 · 仅允许 UTF-8 文本，禁止包含密钥或密码。
    </div>
    {!content && <Alert type="warning" title="当前内容为空，写入将清空文件。" />}
  </>
}

export type FileBaseline = { path: string; source: string; reference?: string; validation: string; hashes: Map<string, string> }

async function fileDigest(value: string) {
  if (!crypto.subtle || !validContent(value)) return ''
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(value))
  return Array.from(new Uint8Array(digest), n => n.toString(16).padStart(2, '0')).join('')
}

export function FileChecks({ value, change }: { value?: string; change: (format: string) => void }) {
  return <>{['JSON', 'INI'].map(format => <Checkbox key={format} checked={value === format}
    onChange={e => change(e.target.checked ? format : '')}>检查 {format} 语法</Checkbox>)}</>
}

export function FileCheckResult({ value, format }: { value: string; format?: string }) {
  if (!format) return null
  const problem = fileProblem(value, format)
  return <>
    <span className={problem ? s.problem : s.muted}>{problem || format + ' 语法通过'}</span>
    {format === 'INI' && <span className={s.muted}>基础格式检查支持键值、节名和以 # 或分号开头的注释，每节内键名唯一。</span>}
  </>
}

function Difference({ source, other }: { source: string; other: string }) {
  const { lines, removed, added, grouped } = lineChanges(other, source)
  return <details>
    <summary>逐行对照 · 新增 {added} 行 · 移除 {removed} 行{added + removed > 60 ? '（最多显示 60 行）' : ''}</summary>
    <div className={s.muted}>减号为目标原文行号，加号为参考文件行号。回执可能已经脱敏。{grouped && '差异范围较大，中间段按整段替换展示。'}</div>
    <pre className={s.wrap}>{lines.join('\n') || '显示内容相同，原文件摘要不同。'}</pre>
  </details>
}

export function FileComparison({ data, prepare }: {
  data: OpsDetail
  prepare?: (nodes: string[], content: string, baseline: FileBaseline) => void
}) {
  const files = data.results.filter(v => v.status === 'success' && /^[a-f0-9]{64}$/.test(v.after))
  const [choice, choose] = useState('')
  const [selected, pick] = useState<string[]>([])
  const [local, toggle] = useState(false)
  const [content, change] = useState('')
  const [validate, check] = useState('')
  const [verified, verify] = useState<{ value: string; digest: string }>()
  const name = (id: string) => data.targets.find(t => t.node === id)?.name ?? id
  const remote = files.find(v => v.node === choice) ?? files[0]
  const value = local ? content : remote?.output ?? ''
  useEffect(() => {
    let live = true
    void fileDigest(value).then(digest => { if (live) verify({ value, digest }) }, () => { if (live) verify(undefined) })
    return () => { live = false }
  }, [value])
  if (!remote) return null
  const digest = verified?.value === value ? verified.digest : ''
  const source = local ? { node: '', output: value, after: digest } : remote
  const path = data.definition.path
  const eligible = (id: string) => data.fileActions?.find(v => v.node === id)
  const targets = files.filter(v => v.after !== source.after && selected.includes(v.node) && eligible(v.node)?.mode === 'compare')
  const canUse = !!digest && source.after === digest && !!value
  const problem = fileProblem(value, validate)
  return <section className={s.note} aria-label="配置文件对比">
    <div className={s.stack}>
      <strong>配置文件对比 · {path}</strong>
      <div className={s.actions}>
        <Checkbox checked={local} onChange={e => { toggle(e.target.checked); pick([]) }}>使用本地参考文件</Checkbox>
        <FileChecks value={validate} change={check} />
      </div>
      {local ? <LocalFile content={content} update={v => { change(v); pick([]) }} /> :
      <div className={s.field}>参考服务器<Select aria-label="参考服务器" value={source.node} onChange={v => { choose(v); pick([]) }}
        options={files.map(v => ({ value: v.node, label: name(v.node) + ' · ' + v.node.slice(0, 6) }))} /></div>}
      <FileCheckResult value={value} format={validate} />
      <div className={s.code}>参考摘要 {source.after}</div>
      <div>已读取 {files.length} 台 · 与参考文件不同 {files.filter(v => v.after !== source.after).length} 台 · 未读取 {data.results.length - files.length} 台</div>
      {!canUse && <div className={s.muted}>空文件或无法验证原文完整性，仅供对照，不能作为下发内容。</div>}
      {files.filter(v => v.node !== source.node).map(v => <div key={v.node}>
        <div className={s.actions}>
          {prepare && canUse && v.after !== source.after && eligible(v.node)?.mode === 'compare' && <Checkbox aria-label={'选择 ' + name(v.node)} checked={selected.includes(v.node)}
            onChange={e => pick(e.target.checked ? [...selected, v.node] : selected.filter(id => id !== v.node))} />}
          <strong>{name(v.node)}</strong>
          {prepare && v.after !== source.after && eligible(v.node)?.mode !== 'compare' &&
            <span className={s.muted}>已排除 · {fileExclusions[eligible(v.node)?.reason ?? ''] || '请重新读取并核对权限'}</span>}
          <span>{v.after === source.after ? '相同' : '有差异'}</span>
          <CopyValue compact label="复制文件摘要" value={v.after} />
        </div>
        {v.after !== source.after && <Difference source={source.output} other={v.output} />}
      </div>)}
      {prepare && <div className={s.actions}>
        <Button disabled={!!problem || !canUse || !targets.length} onClick={() => prepare(targets.map(v => v.node), source.output,
          { path, source: local ? '本地参考文件' : name(source.node), reference: local ? undefined : source.node, validation: validate, hashes: new Map(targets.map(v => [v.node, v.after])) })}>向所选服务器分发（{targets.length}）</Button>
        <span className={s.muted}>先生成写入草稿，重新预检目标文件后再确认。</span>
      </div>}
    </div>
  </section>
}
