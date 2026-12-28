import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import { Client, Failure } from '../../api/client'
import type { BuildProduct, DeliveryCapacity, DeliveryCheck, DeliveryEstimate, JobInventory, RepoLock } from '../../api/generated'
import { byteUnits, displayBytes, parseBytes, type ByteUnit } from './capacityUnits'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

const numbers = new Intl.NumberFormat('zh-CN')
const amount = (value?: number | null, exact?: string) => exact ? numbers.format(BigInt(exact)) : value == null ? '待实测' : numbers.format(value)
const dimensions: Record<string, [string, string]> = {
  source_files: ['源码文件数', '个'],
  source_bytes: ['源码归档', '字节'],
  product_entries: ['条目数', '个'],
  product_bytes: ['产物合计', '字节'],
}

export function capacityMessage(c: DeliveryCheck) {
  if (c.code === 'build_credential') return c.blocked
    ? '作业秘密与导出产物互斥。请将需要秘密的操作放在单独步骤，导出步骤不要传入 credential。'
    : '构建步骤使用作业秘密，不能导出产物。'
  const rule = dimensions[c.code]
  if (!rule) return '请核对原记录'
  const [name, unit] = rule
  const label = (c.product ? '产物 ' + c.product + ' ' : '') + name
  const used = (c.atLeast ? '至少 ' : '') + amount(c.used, c.exact) + (c.used == null && !c.exact ? '' : ' ' + unit)
  const sample = label + ' · ' + used + (c.atLeast ? ' · 合计待实测' : '')
  if (!c.limit) return sample
  return sample + ' · 当时上限 ' + amount(c.limit) + ' ' + unit + (c.blocked ? '，旧规则判定超限' : '') + '。当前仅供参考。'
}

const checkoutErrors: Record<string, string> = {
  source_git_client: '运行阵序的主机找不到 Git 客户端。请在该主机安装 Git，确认阵序服务账号能运行 git 命令后重试。',
  source_host_key: 'Git 服务器指纹已变化，已中止连接。请先与仓库管理员核对主机密钥。',
  source_auth: 'Git 凭据无效，请核对本人凭据版本与仓库只读权限。',
  source_fetch: '平台拉取仓库失败。请检查来源与只读凭据、提交、网络及平台临时盘空间后重新锁定。',
  source_tree: '源码树或子模块校验失败。请检查相对路径、链接、子模块来源和提交后重新锁定。',
  source_object: '读取 Git 或 LFS 对象失败。请检查对象完整性、LFS 可用性和临时盘空间后重新锁定。',
  source_scratch: '平台暂存源码失败。请检查平台临时目录的可用空间与写入权限后重新锁定。',
  source_store: '平台写入源码归档失败。请检查平台数据目录的可用空间和写入权限后重新锁定。',
}

// Only interactive checkouts have this error extension. Keep the request id
// and never display arbitrary text or source paths from upstream responses.
export function checkoutFailure(error: unknown): never {
  if (error instanceof Failure && error.status === 422) {
    if (Object.hasOwn(checkoutErrors, error.code)) {
      error.message = checkoutErrors[error.code] + (error.issue.requestId ? ' · ' + error.issue.requestId : '')
      throw error
    }
  }
  throw error
}

const stamp = (value: number) => new Date(value).toLocaleString()

export function CapacityResult({ value }: { value: DeliveryCapacity }) {
  const historical = !value.source
  const credential = value.checks.some(c => c.code === 'build_credential' && c.blocked)
  const source = value.source === 'lock' && value.lockedAt ? '源码来自仓库锁定（' + stamp(value.lockedAt) + '），产物按填写值'
    : value.source === 'inventory' ? '作业盘点' : '手工填写'
  return <div aria-live="polite" className={s.note}>
    <strong>{historical ? '历史容量试算' : '容量试算结果'}</strong>
    {historical ? <div>原记录保留当时的判断。当前交付不按这些数值拦截，凭据规则仍然有效。</div> :
      <div>{source} · {value.sampledAt && '试算于 ' + stamp(value.sampledAt)} · 产物 {value.productCount} 项</div>}
    {value.checks.map(c => <div key={c.code + c.product} className={c.code === 'build_credential' && credential ? s.problem : undefined}>{capacityMessage(c)}</div>)}
    <div className={s.muted}>请按实际占用预留构建机、平台存储和部署目标的空间。</div>
  </div>
}

// Recalculate a historical snapshot without overwriting handover evidence.
export function SavedCapacity({ value, inventory, client, projectId }: {
  value: DeliveryCapacity; inventory: JobInventory; client: Client; projectId: string
}) {
  const [enabled, set] = useState(false)
  const result = useQuery(client, 'deliveryCapacity', {
    projectId, estimate: inventory.estimate ?? { products: [] }, jobCredential: usesSecret(inventory),
  }, enabled)
  return <>
    <CapacityResult value={value} />
    {!value.source && inventory.estimate && <div className={s.actions}>
      <Button loading={enabled && !result.error && !result.data}
        onClick={() => enabled ? result.reload() : set(true)}>按当前规则试算</Button>
      <span className={s.muted}>保留原盘点和双跑证据。登记新的双跑结果时会重新判断。</span>
    </div>}
    {result.error && <Alert type="error" title={result.error} />}
    {result.data && <CapacityResult value={result.data} />}
  </>
}

export function CapacityNotice() {
  return <div className={s.muted}>容量试算可跳过，按实际机器和存储空间安排交付。只读检出凭据可用于导出，构建步骤传入作业秘密时不能导出产物。</div>
}

export function EstimateSummary({ value: e }: { value: DeliveryEstimate }) {
  return <div className={s.note}>
    <div>归档字节数 {amount(e.archiveBytes, e.archiveBytesExact)} · 源码文件数 {amount(e.sourceFiles, e.sourceFilesExact)}</div>
    {e.products?.map((p, i) => <div key={i}>产物 {i + 1} · 字节数 {amount(p.bytes, p.bytesExact)} · 条目数 {amount(p.entries, p.entriesExact)}</div>)}
    {!e.products?.length && <div>构建产物待实测</div>}
  </div>
}

function Bytes({ label, value, exact, edit }: {
  label: string; value?: number | null; exact?: string; edit: (v?: number, exact?: string) => void
}) {
  const [unit, setUnit] = useState<ByteUnit>('B')
  const [typing, type] = useState<{ text: string; bytes: string | null }>()
  const stored = exact ?? (value == null ? '' : String(value))
  const active = typing && (typing.bytes ?? '') === stored
  const invalid = active && typing.bytes === null
  const raw = active ? typing.text : displayBytes(stored, unit)
  return <div className={s.field}>
    <span>{label.replace('字节数', '大小')}</span>
    <div className={s.actions}>
      <Input className={s.grow} aria-label={label} inputMode="decimal" value={raw} placeholder="待实测" status={invalid ? 'error' : undefined}
        onChange={e => {
          const text = e.target.value
          const bytes = parseBytes(text, unit)
          type({ text, bytes })
          if (!bytes) edit()
          else if (Number.isSafeInteger(Number(bytes))) edit(Number(bytes))
          else edit(undefined, bytes)
        }} />
      <Select aria-label={label + '单位'} value={unit} disabled={invalid}
        options={Object.keys(byteUnits).map(value => ({ value, label: value === 'B' ? '字节' : value }))}
        onChange={v => { type(undefined); setUnit(v) }} />
    </div>
    {invalid ? <span className={s.problem} role="alert">请输入可换算为整数字节的非负数。该项暂按未知处理，可清空跳过。</span>
      : <span className={s.code}>{stored ? numbers.format(BigInt(stored)) + ' 字节 · ' +
          displayBytes(stored, unit === 'MiB' ? 'GiB' : 'MiB') + (unit === 'MiB' ? ' GiB' : ' MiB') : '未填写，按未知处理'}</span>}
  </div>
}

function Count({ label, value, exact, edit, fixed }: {
  label: string; value?: number | null; exact?: string; edit: (v?: number, exact?: string) => void; fixed?: boolean
}) {
  return <div className={s.field}>{label}
    <InputNumber<string> stringMode aria-label={label} controls={false} min="0" precision={0}
      value={exact ?? (value == null ? null : String(value))} placeholder="待实测" disabled={fixed}
      onChange={raw => {
        if (raw == null) return edit()
        if (!/^\d+$/.test(raw)) return
        const n = Number(raw)
        if (Number.isSafeInteger(n)) edit(n)
        else edit(undefined, raw.replace(/^0+/, ''))
      }} style={{ width: '100%' }} />
  </div>
}

const usesSecret = (v: JobInventory) => v.facts.some(f => f.area === 'credentials' && f.note === 'delivery')

type Props = {
  client: Client, projectId: string, lock?: RepoLock, declared?: BuildProduct[],
  inventory?: { value: JobInventory, change: (estimate: DeliveryEstimate) => void },
}

export default function Capacity({ client, projectId, lock, declared, inventory }: Props) {
  const [local, change] = useState<DeliveryEstimate>({ products: [] })
  const [secret, setSecret] = useState(false)
  const [submitted, submit] = useState('')
  const [lockId, reference] = useState<string>()
  const initial = inventory?.value.estimate ?? local
  const [order, track] = useState<BuildProduct[]>([])
  const estimates = new Map(order.map((item, index) => [item, initial.products?.[index]]))
  const products = declared?.map(p => p.kind === 'file' ? { ...estimates.get(p), entries: 1, entriesExact: undefined } : estimates.get(p) ?? {}) ?? initial.products ?? []
  const estimate = { ...initial, products }
  const jobCredential = inventory ? usesSecret(inventory.value) : secret
  const input = { projectId, estimate, jobCredential, lockId }
  const key = JSON.stringify(input)
  const result = useQuery(client, 'deliveryCapacity', input, key === submitted)
  const edit = (patch: Partial<DeliveryEstimate>, id?: string) => {
    submit('')
    if ('archiveBytes' in patch || 'sourceFiles' in patch) reference(id)
    if (declared) track(declared)
    const update = inventory?.change ?? change
    update({ ...estimate, ...patch })
  }
  return <div>
    <CapacityNotice />
    <details>
      <summary>试算交付容量</summary>
      <div className={s.stack}>
        <div>文件与条目数填整数，大小可换算单位，未知留空。1 GiB = 1,024 MiB。试算不会拉取仓库或执行脚本。</div>
        <div className={s.muted}>多仓库、子模块和拉取后的 LFS 文件合并计算。请填完整 tar 大小，含文件头、填充和结尾。检出目录只决定放置位置。</div>
        {lock && <div className={s.actions}>
          <Button onClick={() => edit({ archiveBytes: lock.bytes, sourceFiles: lock.files, archiveBytesExact: undefined, sourceFilesExact: undefined }, lock.id)}>引用最近一次锁定</Button>
          <span className={s.muted}>修订 {lock.revision} · {new Date(lock.createdAt).toLocaleString()}，{lockId === lock.id ? '已引用，修改源码数值后按手工填写试算' : '仅供对照'}</span>
        </div>}
        <div className={s.fields}>
          <Bytes label="源码归档字节数" value={estimate.archiveBytes} exact={estimate.archiveBytesExact}
            edit={(archiveBytes, archiveBytesExact) => edit({ archiveBytes, archiveBytesExact })} />
          <Count label="源码文件数" value={estimate.sourceFiles} exact={estimate.sourceFilesExact}
            edit={(sourceFiles, sourceFilesExact) => edit({ sourceFiles, sourceFilesExact })} />
        </div>
        {products.map((p, i) => <div key={i} className={s.fields}>
          {declared?.[i]?.name && <strong className={s.code}>{declared[i]!.name}</strong>}
          <Bytes label={'产物 ' + (i + 1) + ' 字节数'} value={p.bytes} exact={p.bytesExact}
            edit={(bytes, bytesExact) => edit({ products: products.with(i, { ...p, bytes, bytesExact }) })} />
          <Count label={'产物 ' + (i + 1) + ' 条目数'} fixed={declared?.[i]?.kind === 'file'} value={p.entries} exact={p.entriesExact}
            edit={(entries, entriesExact) => edit({ products: products.with(i, { ...p, entries, entriesExact }) })} />
          {!declared && <Button onClick={() => edit({ products: products.filter((_, j) => j !== i) })}>移除试算产物 {i + 1}</Button>}
        </div>)}
        <div className={s.actions}>
          {!declared && <Button onClick={() => edit({ products: [...products, {}] })}>添加试算产物</Button>}
          <span className={s.muted}>{declared ? '按下方配置的产物顺序填写。' : ''}单文件按 1 个条目计算。目录计入内部文件和子目录，不含根目录。</span>
        </div>
        {inventory ? <span>按盘点的凭据用途判断作业秘密。试算数据将随盘点保存。</span> :
          <Checkbox checked={secret} onChange={e => setSecret(e.target.checked)}>构建步骤显式传入作业秘密</Checkbox>}
        <div className={s.actions}><Button onClick={() => key === submitted ? result.reload() : submit(key)}
          loading={key === submitted && !result.data && !result.error}>开始试算</Button></div>
        {result.error && <Alert type="error" title={result.error} />}
        {result.data && <CapacityResult value={result.data} />}
      </div>
    </details>
  </div>
}
