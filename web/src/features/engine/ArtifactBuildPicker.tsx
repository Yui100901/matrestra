import { useEffect, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { BuildProduct, GraphPort, GraphValue } from '../../api/generated'
import { productLabel } from '../../api/productPorts'
import { useQuery } from '../../patterns/useQuery'
import { fillBuild, matchBuild, sameProduct, type ProductInput } from './artifactBuilds'
import s from '../../patterns/Fields.module.css'

export function ProductChoice({ client, projectId, label, value, change, disabled }: {
  client: Client; projectId: string; label: string; value?: BuildProduct
  change: (p?: BuildProduct) => void; disabled?: boolean
}) {
  const definitions = useQuery(client, 'deliveryProductDefinitions', { id: projectId })
  const products = definitions.data?.items.map(d => d.product).filter(p => p.kind === 'directory' || p.kind === 'file') ?? []
  return <div className={s.field}>{label}
    <Select aria-label={label} allowClear showSearch={{ optionFilterProp: 'label' }} disabled={disabled}
      placeholder="按项目产物名称选择" value={value && productLabel(value)}
      options={products.map(p => ({ value: productLabel(p), label: productLabel(p) }))}
      onChange={name => change(products.find(p => productLabel(p) === name))} />
    {value && definitions.data && !products.some(p => sameProduct(p, value)) &&
      <span>沿用已保存的产物名称、类型和路径。当前登记已变更。</span>}
    {definitions.error && <Alert type="warning" title={definitions.error} />}
  </div>
}

export default function ArtifactBuildPicker({ client, projectId, ports, inputs, fill, disabled }: {
  client: Client; projectId: string; ports: GraphPort[]; inputs: GraphValue[]; disabled: boolean
  fill: (v: GraphValue[]) => void
}) {
  const [opened, open] = useState(false)
  const [manual, bind] = useState<Record<string, BuildProduct | undefined>>({})
  const [query, type] = useState('')
  const [search, find] = useState('')
  const [pages, page] = useState<string[]>([])
  const [runId, choose] = useState('')
  const [prior, remember] = useState<GraphValue[]>([])
  const [applied, mark] = useState('')
  const selected: ProductInput[] = ports.flatMap(p => {
    const product = p.product ?? manual[p.name]
    return product ? [{ ...p, product }] : []
  })
  const products = selected.map(p => p.product)
  useEffect(() => {
    const timer = window.setTimeout(() => find(query.trim()), 200)
    return () => window.clearTimeout(timer)
  }, [query])
  const list = useQuery(client, 'deliveryArtifactBuilds', { projectId, products, search, before: pages.at(-1) },
    opened && !!products.length && query.trim() === search)
  const items = list.data?.items ?? []
  const current = items.find(v => v.runId === runId)
  const detail = useQuery(client, 'deliveryArtifactBuilds', { projectId, products, runId }, !!current)
  const result = detail.data?.items[0]?.runId === runId ? detail.data : undefined
  const matches = matchBuild(selected, result?.artifacts ?? [], projectId, runId)
  const next = fillBuild(inputs, matches, prior)
  const clear = () => { choose(''); mark('') }
  const move = (p: string[]) => { page(p); clear() }
  return <details className={s.note} onToggle={e => open(e.currentTarget.open)}>
    <summary>按构建记录填入产物</summary>
    {opened && <div className={s.stack}>
      <span>同次运行按名称、类型和路径匹配。保留默认值和手动选择，缺失或重复的产物请单独补选。</span>
      {ports.filter(p => !p.product).map(p => <ProductChoice key={p.name} client={client} projectId={projectId}
        label={'匹配产物 · ' + (p.label || p.name)} value={manual[p.name]} disabled={disabled}
        change={product => { bind({ ...manual, [p.name]: product }); move([]) }} />)}
      {!!products.length && <>
        <Input aria-label="查找构建名称或运行 ID" placeholder="查找构建名称或运行 ID" maxLength={200} value={query}
          disabled={disabled} onChange={e => { type(e.target.value); move([]) }} />
        <Select aria-label="来源构建" placeholder="选择构建记录" value={current?.runId} disabled={disabled} loading={!list.data && !list.error}
          options={items.map(v => ({ value: v.runId, label: [v.name, 'v' + v.version, new Date(v.createdAt).toLocaleString(), v.runId].join(' · ') }))}
          onChange={id => { choose(id); mark('') }} />
        <div className={s.actions}>
          {!!pages.length && <Button size="small" disabled={disabled} onClick={() => move(pages.slice(0, -1))}>上一页构建</Button>}
          {list.data?.more && <Button size="small" disabled={disabled} onClick={() => move([...pages, items.at(-1)!.runId])}>下一页构建</Button>}
          <Button size="small" disabled={disabled} onClick={() => { list.reload(); detail.reload(); move([]) }}>刷新构建记录</Button>
        </div>
        {list.data && !items.length && <span>未找到有权查看且含所选产物的构建。</span>}
        {(detail.error || list.error) && <Alert type="warning" title={detail.error || list.error} />}
        {result && matches.map(({ port, items, id }) => {
          const value = inputs.find(v => v.name === port.name)?.value
          const retained = value && !prior.some(v => v.name === port.name && value === v.value)
          return <div key={port.name} className={s.field}>
            <strong>{port.label || port.name} · {productLabel(port.product)}</strong>
            {retained ? '已保留手动选择' : id ? <span className={s.code}>{items[0]!.step} · {items[0]!.platform} · {items[0]!.digest}</span> :
              items.length ? '有多个候选，请选择具体版本' : '缺少可用版本，请补选'}
            {!retained && items.length > 1 && <Select aria-label={'消除冲突 ' + port.name} disabled={disabled}
              placeholder="选择来源步骤与摘要" options={items.map(v => ({ value: v.id, label: [v.step, v.platform, v.digest, v.id].join(' · ') }))}
              onChange={value => fill([...inputs.filter(v => v.name !== port.name), { name: port.name, value }])} />}
          </div>
        })}
        <div className={s.actions}><Button disabled={disabled || !result} loading={!!current && !result && !detail.error}
          onClick={() => { fill(next.inputs); remember(next.filled); mark(runId) }}>填入产物版本</Button>
          {applied && applied === runId && result && <span role="status">已按构建记录填入 {prior.length} 项，请核对下方输入。</span>}
        </div>
      </>}
    </div>}
  </details>
}
