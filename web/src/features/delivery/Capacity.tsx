import { useState } from 'react'
import { Alert, Button, Checkbox, InputNumber } from 'antd'
import { Client, Failure } from '../../api/client'
import type { BuildProduct, DeliveryCapacity, DeliveryCheck, DeliveryEstimate, JobInventory, Problem, RepoLock } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

const numbers = new Intl.NumberFormat('zh-CN')
const amount = (v: number | null | undefined) => v == null ? '待实测' : numbers.format(v)
const dimensions: Record<string, [string, string, string]> = {
  source_files: ['源码文件数', '个', '在 Git 中排除非构建目录，或按服务拆分交付单元。'],
  source_bytes: ['源码归档', '字节', '在 Git 中排除非构建目录，或拆分交付单元。更改检出目录不会减少文件。'],
  product_entries: ['条目数', '个', '移除缓存和临时目录，或拆成两个不重叠的产物，合计仍受 16 MiB 限制。'],
  product_bytes: ['产物合计', '字节', '仅保留运行必需文件，或使用独立构建产出。改成同一次构建的两项产物仍会合计。'],
}

export function capacityMessage(c: DeliveryCheck) {
  if (c.code === 'build_credential') return c.blocked
    ? '作业秘密与导出产物互斥。把需用秘密的操作移到单独步骤，导出步骤不要传入 credential。'
    : '构建步骤使用作业秘密，不能导出产物。'
  const rule = dimensions[c.code]
  if (!rule) return '请核对交付容量'
  const [name, unit, advice] = rule
  const label = (c.product ? '产物 ' + c.product + ' ' : '') + name
  const used = (c.atLeast ? '至少 ' : '') + amount(c.used) + (c.used == null ? '' : ' ' + unit)
  const detail = label + ' · ' + used + ' / 上限 ' + amount(c.limit) + ' ' + unit
  if (c.used == null) return detail
  if (c.blocked) return detail + '，' + (c.atLeast ? '至少' : '') + '超出 ' + amount(c.used - c.limit) + ' ' + unit + '。' + advice
  return detail + (c.atLeast ? ' · 合计待实测' : c.used === c.limit ? ' · 已达上限' : '')
}

const checkoutErrors: Record<string, string> = {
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
    const c = (error.issue as Problem & { capacity?: DeliveryCheck }).capacity
    if (c && c.code === error.code && ['source_bytes', 'source_files'].includes(c.code) && c.blocked &&
        Number.isSafeInteger(c.limit) && Number.isSafeInteger(c.used) && c.used != null && c.used > c.limit) {
      error.message = capacityMessage(c) + (error.issue.requestId ? ' · ' + error.issue.requestId : '')
    }
  }
  throw error
}

export function CapacityResult({ value }: { value: DeliveryCapacity }) {
  return <div aria-live="polite" className={s.note}>
    <strong>{value.blocked ? '容量初筛发现阻断项' : '容量试算结果'}</strong>
    {value.checks.map(c => <div key={c.code + c.product} className={c.blocked ? s.problem : undefined}>{capacityMessage(c)}</div>)}
    <div className={s.muted}>仅核对已填数值，最终以实际锁定、构建和产物登记为准。</div>
  </div>
}

export function CapacityNotice() {
  return <div className={s.note}>
    <strong>源码归档和构建产物各限 16 MiB</strong>
    <div>旧容量试算按 4,096 个源码文件、产物合计 16 MiB、每项 2,048 个条目计算。试算可留空。</div>
    <div>禁止写入明文秘密。仅用只读凭据检出仓库可导出产物，给构建步骤传入作业秘密（credential）则不能导出。</div>
  </div>
}

export function EstimateSummary({ value: e }: { value: DeliveryEstimate }) {
  return <div className={s.note}>
    <div>归档字节数 {amount(e.archiveBytes)} · 源码文件数 {amount(e.sourceFiles)}</div>
    {e.products?.map((p, i) => <div key={i}>产物 {i + 1} · 字节数 {amount(p.bytes)} · 条目数 {amount(p.entries)}</div>)}
    {!e.products?.length && <div>构建产物待实测</div>}
  </div>
}

function Count({ label, value, edit, fixed }: {
  label: string, value?: number | null, edit: (v: number | null) => void, fixed?: boolean
}) {
  return <div className={s.field}>{label}
    <InputNumber aria-label={label} controls={false} min={0} max={2 ** 52 - 1} precision={0}
      value={value ?? null} placeholder="待实测" disabled={fixed} onChange={edit} style={{ width: '100%' }} />
  </div>
}

type Props = {
  client: Client, projectId: string, lock?: RepoLock, declared?: BuildProduct[],
  inventory?: { value: JobInventory, change: (estimate: DeliveryEstimate) => void },
}

export default function Capacity({ client, projectId, lock, declared, inventory }: Props) {
  const [local, change] = useState<DeliveryEstimate>({ products: [] })
  const [secret, setSecret] = useState(false)
  const [submitted, submit] = useState('')
  const initial = inventory?.value.estimate ?? local
  const [order, track] = useState<BuildProduct[]>([])
  const estimates = new Map(order.map((item, index) => [item, initial.products?.[index]]))
  const products = declared?.map(p => p.kind === 'file' ? { ...estimates.get(p), entries: 1 } : estimates.get(p) ?? {}) ?? initial.products ?? []
  const estimate = { ...initial, products }
  const jobCredential = inventory ? inventory.value.facts.some(f => f.area === 'credentials' && f.note === 'delivery') : secret
  const input = { projectId, estimate, jobCredential }
  const key = JSON.stringify(input)
  const result = useQuery(client, 'deliveryCapacity', input, key === submitted)
  const edit = (patch: Partial<DeliveryEstimate>) => {
    submit('')
    if (declared) track(declared)
    const update = inventory?.change ?? change
    update({ ...estimate, ...patch })
  }
  return <div>
    <CapacityNotice />
    <details>
      <summary>试算交付容量</summary>
      <div className={s.stack}>
        <div>填写已知的整数，未知留空。1 MiB 为 1,048,576 字节。试算不会拉取仓库或执行脚本。</div>
        <div className={s.muted}>多仓库、子模块和拉取后的 LFS 文件合并计算。请填完整 tar 大小，含文件头、填充和结尾。检出目录只决定放置位置。</div>
        {lock && <div className={s.actions}>
          <Button onClick={() => edit({ archiveBytes: lock.bytes, sourceFiles: lock.files })}>引用最近一次锁定</Button>
          <span className={s.muted}>修订 {lock.revision} · {new Date(lock.createdAt).toLocaleString()}，仅供对照</span>
        </div>}
        <div className={s.fields}>
          <Count label="源码归档字节数" value={estimate.archiveBytes} edit={archiveBytes => edit({ archiveBytes })} />
          <Count label="源码文件数" value={estimate.sourceFiles} edit={sourceFiles => edit({ sourceFiles })} />
        </div>
        {products.map((p, i) => <div key={i} className={s.fields}>
          {declared?.[i]?.name && <strong className={s.code}>{declared[i]!.name}</strong>}
          <Count label={'产物 ' + (i + 1) + ' 字节数'} value={p.bytes} edit={bytes => edit({ products: products.with(i, { ...p, bytes }) })} />
          <Count label={'产物 ' + (i + 1) + ' 条目数'} fixed={declared?.[i]?.kind === 'file'} value={p.entries} edit={entries => edit({ products: products.with(i, { ...p, entries }) })} />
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
