import { useId } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { BuildProduct } from '../../api/generated'
import { moveProduct, type productIssues, wholeWorkspace } from '../../api/productPorts'
import s from '../../patterns/Fields.module.css'

type Props = {
  products: BuildProduct[]
  issues: ReturnType<typeof productIssues>
  update: (products: BuildProduct[]) => void
  previous?: BuildProduct[]
}

export default function ProductEditor({ products, previous, issues, update }: Props) {
  const prefix = useId()
  const whole = wholeWorkspace(products)
  const current = new Set(products.map(p => p.name))
  const missing = previous?.filter(p => !current.has(p.name)).map(p => p.name) ?? []
  const change = (i: number, value: BuildProduct) => update(products.with(i, value))
  return <section className={s.stack} aria-label="构建产物">
    <div><strong>构建产物 · {products.length} 项</strong>
      <div className={s.muted}>可以不导出。执行图按名称选择产物，调整顺序不会更改绑定。名称以小写字母开头，可含数字和下划线。</div>
    </div>
    {missing.length > 0 && <Alert type="warning" showIcon title="保存后需要检查引用"
      description={'已移除或改名的产物有 ' + missing.join('、') + '。请在执行图切换到新配置版本后，重新选择对应的下游输入。'} />}
    {products.map((p, i) => {
      const issue = issues[i]!
      const id = prefix + '-' + i
      return <div key={i} className={s.stack} role="group" aria-label={'产物 ' + (i + 1)}>
        <div className={s.row}>
          <strong className={s.grow}>产物 {i + 1}</strong>
          <div className={s.actions}>
            <Button aria-label={'上移产物 ' + (i + 1)} disabled={i === 0} onClick={() => update(moveProduct(products, i, -1))}>上移</Button>
            <Button aria-label={'下移产物 ' + (i + 1)} disabled={i === products.length - 1} onClick={() => update(moveProduct(products, i, 1))}>下移</Button>
            <Button aria-label={'移除产物 ' + (i + 1)} onClick={() => update(products.filter((_, j) => j !== i))}>移除</Button>
          </div>
        </div>
        <div className={s.fields}>
          <label className={s.field}>名称<Input aria-label={'产物名称 ' + (i + 1)} placeholder="app" value={p.name} maxLength={40}
            status={p.name && issue.name ? 'error' : undefined} aria-describedby={id + '-name'} aria-invalid={!!issue.name}
            onChange={e => change(i, { ...p, name: e.target.value })} />
            <span id={id + '-name'} aria-live="polite">{p.name && issue.name}</span></label>
          <div className={s.field}>类型<Select aria-label={'产物类型 ' + (i + 1)} options={[{ value: 'file', label: '文件' }, { value: 'directory', label: '目录' }]}
            value={p.kind} onChange={kind => change(i, { ...p, kind, path: whole && kind === 'file' ? '' : p.path })} /></div>
          <label className={s.field}>工作区相对路径<Input aria-label={'产物路径 ' + (i + 1)} value={p.path} placeholder="out/app"
            status={p.path && issue.path ? 'error' : undefined} aria-describedby={id + '-path'} aria-invalid={!!issue.path}
            onChange={e => change(i, { ...p, path: e.target.value })} />
            <span id={id + '-path'} aria-live="polite">{p.path && issue.path}</span></label>
        </div>
      </div>
    })}
    <div className={s.actions}>
      {whole ? <Button onClick={() => update([{ ...products[0]!, path: '' }])}>仅保存指定路径</Button> : <>
        <Button onClick={() => update([...products, { kind: 'file', path: '', name: '' }])}>登记构建产物</Button>
        {(!products.length || products.length === 1 && !products[0]?.path) &&
          <Button onClick={() => update([{ name: products[0]?.name || 'workspace', kind: 'directory', path: '.' }])}>保存工作目录</Button>}
        {products.some(v => v.kind === 'directory') && <span className={s.muted}>目录填 . 可归档整个工作区，只能配置这一项。</span>}
      </>}
      {products.some(v => !v.name || !v.path) && <span className={s.muted}>请补全每项名称和路径，或移除空行。</span>}
    </div>
  </section>
}
