import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Pagination, Select } from 'antd'
import type { Node, NodeImportReport, NodeImportRow, NodeSelection, NodeTable, NodeType } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageHeader, Panel, Status } from '../../ui'
import { useRead } from '../../patterns/useRead'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import NextStep from '../../patterns/NextStep'
import Sensitive from '../../patterns/Sensitive'
import { actions, download, exportRows, header, limit, writable } from './table'
import { encodeFile } from '../../patterns/file'
import { has, options, typeTitle } from './labels'
import s from '../../patterns/Fields.module.css'

type Props = Pick<Context, 'client' | 'account'> & { close: () => void; refresh: () => Promise<void>; types: NodeType[]; matches: Node[] }

function Result({ report }: { report: NodeImportReport }) {
  return <details className={s.note}>
    <summary>{report.source} · {new Date(report.at).toLocaleString()} · 可见 {report.rows.length} 行</summary>
    <p>批次 <CopyableID value={report.id} label="复制导入批次号" /></p>
    {report.rows.map(r => <div className={s.row} key={r.line}>
      第 {r.line} 行 · {actions[r.action]} · {r.name} · 写入修订 {r.revision}
      <CopyableID value={r.id} label="复制节点标识" />
    </div>)}
  </details>
}

function Line({ row: r, types }: { row: NodeImportRow; types: NodeType[] }) {
  const type = types.find(t => t.id === r.typeId)
  return <div className={s.grow}>
    <span>{r.line ? '第 ' + r.line + ' 行' : '文件'}　</span>
    <Status tone={r.problem ? 'danger' : writable(r) ? 'success' : 'neutral'}>{actions[r.action]}</Status>
    {r.problem ? <div className={s.problem}>{r.column} · {r.problem}</div> : <>
      <div>{r.action === 'update' && r.prior + ' → '}<strong>{r.name}</strong></div>
      <div className={s.code}>{r.id || r.key}{!!r.revision && ' · 修订 ' + r.revision}</div>
      <span className={s.muted}>{type ? typeTitle(type) : r.typeId} · 类型版本 {r.version}</span>
      {r.frozen ? <div>此修订已冻结，改名后需要重新冻结目标。</div> :
        r.referenced && <div>此节点已有引用，改名后请核对使用旧修订的任务。</div>}
    </>}
  </div>
}

export default function NodeImport({ account, client, types, matches, refresh, close }: Props) {
  const history = useRead(client, 'nodeTableHistory')
  const { busy, error, run, clear } = useAction()
  const [operation, begin] = useState<'export' | 'preview' | 'apply'>()
  const exporting = busy && operation === 'export'
  const previewing = busy && operation === 'preview'
  const [pasted, paste] = useState('')
  const [file, upload] = useState<File>()
  const [source, label] = useState('')
  const [message, explain] = useState('')
  const [plan, show] = useState<{ table: NodeTable; rows: NodeImportRow[] }>()
  const [receipt, saved] = useState<NodeImportReport>()
  const [selection, review] = useState<NodeSelection>()
  const [selected, select] = useState<number[]>([])
  const [filter, change] = useState('')
  const [page, to] = useState(1)
  const canExport = has(account, 'catalog.export') && has(account, 'nodes.manage')
  const dirty = !!(file || pasted)
  const discard = useDraft(dirty)
  const rows = plan?.rows ?? []
  const valid = rows.filter(writable)
  const errors = rows.filter(r => r.problem)
  const filtered = rows.filter(v => !filter || v.action === filter)
  const picked = valid.filter(v => selected.includes(v.line))
  const overwrites = picked.filter(v => v.action === 'update')
  const additionsOnly = picked.length > 0 && !overwrites.length
  const eligible = filtered.filter(writable)
  const hidden = picked.filter(v => filter && v.action !== filter)
  const matched = picked.length - hidden.length
  function selectMatches(checked: boolean) {
    const keep = hidden.map(v => v.line)
    select(checked ? [...keep, ...eligible.map(v => v.line)] : keep)
  }
  const counts = Object.keys(actions).map(k => actions[k] + ' ' + rows.filter(r => r.action === k).length).join(' · ')
  function reset() {
    clear()
    explain('')
    show(undefined)
    saved(undefined)
    select([])
    change('')
    to(1)
  }
  function preview() {
    if (!source.trim() || !dirty) return
    reset()
    void run(async () => {
      begin('preview')
      const format = file ? file.name.split('.').pop()?.toLowerCase() ?? '' : pasted.includes('\t') ? 'tsv' : 'csv'
      if (!['csv', 'tsv', 'xlsx'].includes(format)) { explain('请选择 CSV、TSV 或 XLSX 文件。'); return }
      if ((file?.size ?? pasted.length) > limit) { explain('文件或表格不能超过 512 KiB。'); return }
      const data = file ? new Uint8Array(await file.arrayBuffer()) : new TextEncoder().encode(pasted)
      if (!data.length || data.length > limit) { explain('清单不能为空或超过 512 KiB。'); return }
      const table = { source: source.trim(), format, content: encodeFile(data) }
      show({ table, rows: await client.call('nodeTablePreview', table) })
    })
  }
  async function submit(selection: NodeSelection, token = '') {
    const result = await client.call('nodeTableApply', { selection, token })
    reset(); paste(''); upload(undefined); label(''); saved(result)
    await Promise.all([history.reload(), refresh()])
  }
  function applySelection() {
    if (!plan || !picked.length) return
    const next = { table: plan.table, lines: picked.map(v => v.line) }
    if (!additionsOnly) { review(next); return }
    void run(async () => {
      begin('apply')
      await submit(next)
    })
  }
  function exportList() {
    void run(async () => {
      begin('export')
      const items = await client.call('nodeTableExport', { ids: matches.slice(0, 200).map(n => n.id) })
      if (!items.length) { explain('当前范围没有同时允许改名和导出的节点。'); return }
      download('节点改名清单', exportRows(items))
    })
  }
  return <div className={s.stack}>
    <PageHeader title="导入节点清单" description="先看逐行差异，再勾选要提交的行。不会签发设备身份、授予权限或连接设备。"
      actions={<Button disabled={busy} onClick={() => {
        if (dirty) discard(close, '返回节点清单将丢失本次导入的清单和预览。', '放弃并返回')
        else close()
      }}>返回节点清单</Button>} />
    {receipt && <><Alert type="success" title={'导入完成 · 已写入 ' + receipt.rows.length + ' 行'} /><Result report={receipt} /></>}
    <Panel title="1. 准备清单">
      <div className={s.stack}>
        <div className={s.actions}>
          <Button onClick={() => download('节点导入模板', [header])}>下载中文模板</Button>
          {canExport && <Button disabled={busy || !matches.length} loading={exporting}
            aria-busy={exporting} onClick={exportList}>导出可改名清单</Button>}
        </div>
        {canExport && <span className={s.muted}>按节点清单当前筛选的前 200 项重新核对，仅导出有权改名的节点。</span>}
        <div>新增请填唯一外部编号、节点名称、类型标识和版本。已有节点只改名称，保留节点标识和当前修订，外部编号留空。</div>
        <details>
          <summary>查看六列表头和可用类型</summary>
          <p>{header.join('、')}</p>
          {types.map(t => <div className={s.row} key={t.id}>{typeTitle(t)} · 版本 {t.version}<CopyableID value={t.id} label="复制类型标识" /></div>)}
        </details>
        <label className={s.field}>来源说明<Input value={source} disabled={busy} maxLength={80} placeholder="例如东区十二月盘点"
          onChange={e => { reset(); label(e.target.value) }} /></label>
        <label className={s.field}>选择清单文件
          <input type="file" accept=".csv,.tsv,.xlsx" disabled={busy} onChange={e => {
            const next = e.target.files?.[0]
            if (next) { reset(); paste(''); upload(next) }
            e.target.value = ''
          }} />
        </label>
        {file && <div className={s.actions}><span className={s.wrap}>{file.name}</span>
          <Button disabled={busy} onClick={() => { reset(); upload(undefined) }}>移除文件</Button></div>}
        {!file && <label className={s.field}>或粘贴表格
          <Input.TextArea rows={5} disabled={busy} aria-label="粘贴表格" value={pasted}
            placeholder={header.join('\t')} onChange={e => { reset(); paste(e.target.value) }} />
        </label>}
        <div className={s.muted}>请包含表头，最多 200 行、512 KiB。支持 UTF-8 CSV、制表符或单个工作表的 XLSX。编号列请用文本格式。不要上传公式、地址或凭据。</div>
        <div><Button loading={previewing} aria-busy={previewing} type="primary"
          disabled={busy || !source.trim() || !dirty} onClick={preview}>预览导入</Button></div>
      </div>
    </Panel>
    {(message || error) && <Alert type="error" title={message || error} />}
    {plan && <Panel title="2. 逐行核对">
      <div className={s.stack}>
        <strong>{counts}</strong>
        <div className={s.actions}>
          <Select disabled={busy} aria-label="筛选差异" value={filter} options={options({ '': '全部差异', ...actions })}
            onChange={v => { change(v); to(1) }} />
          {!!errors.length && <Button onClick={() => download('导入错误', [['原行号', '列名', '修正提示'],
            ...errors.map(r => [r.line, r.column, r.problem])])}>下载错误清单</Button>}
        </div>
        {!!valid.length && <>
          <div className={s.actions}>
            <Checkbox disabled={busy || !eligible.length} checked={matched > 0 && matched === eligible.length}
              indeterminate={matched > 0 && matched < eligible.length} onChange={e => selectMatches(e.target.checked)}>
              全选当前筛选可写行（{eligible.length}）</Checkbox>
            {eligible.length > 15 && <span className={s.muted}>包含当前筛选下的所有分页</span>}
            {eligible.length > 0 && eligible.length < valid.length && <Button disabled={busy || picked.length === valid.length}
              onClick={() => select(valid.map(v => v.line))}>选择整份清单的可写行（{valid.length}）</Button>}
          </div>
          {!!hidden.length && <div className={s.note}>
            <div className={s.actions}>
              <strong role="status">已选 {picked.length} 行，当前筛选隐藏 {hidden.length} 行</strong>
              <Button disabled={busy} onClick={() => select(picked.filter(v => v.action === filter).map(v => v.line))}>移除隐藏选择</Button>
            </div>
            <details><summary>查看隐藏的已选行</summary>
              {hidden.map(row => <div className={s.row} key={row.line}><Line row={row} types={types} /></div>)}
            </details>
          </div>}
          {additionsOnly && <details>
            <summary>查看全部拟新增节点（{picked.length}）</summary>
            {picked.map(row => <div key={row.line} className={s.row}><Line row={row} types={types} /></div>)}
          </details>}
          <div className={s.actions}>
            <Button type="primary" disabled={busy || !picked.length} loading={busy && operation === 'apply'}
              aria-busy={busy && operation === 'apply'} onClick={applySelection}>
              {additionsOnly ? '提交新增' : '核对选中行'}（{picked.length}）</Button>
          </div>
        </>}
        {filtered.slice((page - 1) * 15, page * 15).map(r => <div className={s.row} key={r.line}>
          {writable(r) && <Checkbox disabled={busy} aria-label={'选择第' + r.line + '行'} checked={selected.includes(r.line)}
            onChange={e => select(e.target.checked ? [...selected, r.line] : selected.filter(n => n !== r.line))} />}
          <Line row={r} types={types} />
        </div>)}
        {!filtered.length && <NextStep kind="filtered" clear={() => { change(''); to(1) }} />}
        <Pagination disabled={busy} simple hideOnSinglePage total={filtered.length} pageSize={15} current={page} onChange={to} />
      </div>
    </Panel>}
    <Panel title="我的近期导入">
      <div className={s.stack}>
        {history.error && <NextStep kind="error" message={history.error} retry={history.reload} />}
        {history.data?.length === 0 && <span>提交后可在这里按来源核对仍有权读取的节点。</span>}
        {history.data?.filter(v => v.id !== receipt?.id).map(v => <Result report={v} key={v.id} />)}
      </div>
    </Panel>
    {selection && <Sensitive client={client} title="确认写入节点" danger="任何一行的修订、授权或外部编号发生变化，本次提交都会停止。"
      acknowledge={() => client.call('nodeTableReview', { selection })}
      unchanged={async () => {
        const latest = await client.call('nodeTablePreview', selection.table)
        return JSON.stringify(latest.filter(r => selection.lines.includes(r.line))) === JSON.stringify(picked)
      }}
      submit={token => submit(selection, token)} close={() => review(undefined)}>
      <strong>{selection.table.source} · 将写入 {selection.lines.length} 行</strong>
      <span>第 {overwrites.map(r => r.line).join('、')} 行将覆盖已有名称并提升节点修订，类型和端点保持不变。</span>
      {!!hidden.length && <Alert type="warning" title={'包含当前筛选隐藏的 ' + hidden.length + ' 行，请逐行核对。'} />}
      {picked.map(row => <div className={s.row} key={row.line}><Line row={row} types={types} /></div>)}
    </Sensitive>}
  </div>
}
