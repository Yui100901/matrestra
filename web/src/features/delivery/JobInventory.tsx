import type { Client } from '../../api/client'
import Capacity, { EstimateSummary } from './Capacity'
import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select, Tag } from 'antd'
import type { JobFact, JobInventory, JobParameter, MigrationChange, MigrationRef } from '../../api/generated'
import { Panel } from '../../ui'
import { useDraft } from '../../patterns/useDraft'
import { areas, emptyInventory, mappings, options, purposes, recipes, refOf } from './job'
import s from '../../patterns/Fields.module.css'

export function InventorySummary({ value: v }: { value: JobInventory }) {
  return <div className={s.stack}>
    <div className={s.note}><strong>{v.name}</strong> · {recipes[v.recipe]} · 负责人 {v.owner}
      <div>公开参数　{v.parameters.map(p => p.name + ' (' + p.kind + ')').join('、') || '无'}</div>
    </div>
    {v.estimate && <EstimateSummary value={v.estimate} />}
    <div>{v.facts.map(f => <div className={s.row} key={f.area}>
      <strong>{areas[f.area]}</strong><div className={s.grow}>{f.area === 'credentials' ? purposes[f.note] : f.note}</div>
      <Tag color={f.mapping === 'unsupported' || f.mapping !== 'reuse' && !f.resolved ? 'warning' : 'success'}>
        {mappings[f.mapping]}{['rebind', 'rewrite'].includes(f.mapping) && (f.resolved ? ' · 已解决' : ' · 待处理')}
      </Tag>
    </div>)}</div>
  </div>
}

type Props = { client: Client, initial?: JobInventory, current: MigrationRef, busy: boolean, compared: boolean, submit: (v: MigrationChange) => void, close: () => void }

export default function InventoryForm({ client, initial, current, submit, busy, compared, close }: Props) {
  const [v, edit] = useState(initial ?? emptyInventory)
  const set = (part: Partial<JobInventory>) => edit({ ...v, ...part })
  const fact = (area: string, fields: Partial<JobFact>) => set({ facts: v.facts.map(f => f.area === area ? { ...f, ...fields } : f) })
  const param = (index: number, fields: Partial<JobParameter>) => set({
    parameters: v.parameters.map((p, i) => i === index ? { ...p, ...fields } : p),
  })
  const valid = v.name.trim() && v.owner.trim() && v.facts.every(f => f.note.trim()) &&
    v.parameters.every(p => /^[A-Za-z_][A-Za-z0-9_]{0,39}$/.test(p.name) &&
      !/(token|key|password|passwd|secret|credential|auth|private|^matrestra_|^repository$|^artifact$)/i.test(p.name)) &&
    new Set(v.parameters.map(p => p.name)).size === v.parameters.length
  useDraft(initial ? v !== initial : !!(v.name || v.owner || v.estimate || v.parameters.length || v.facts.some(f => f.note && f.area !== 'credentials')))
  return <Panel title={initial ? '修订作业盘点' : '登记自由风格作业'}>
    <div className={s.stack}>
      <Alert type="info" title="只登记简要说明和公开参数名" description="不需要 Jenkins 管理账号。不要粘贴密钥、脚本、环境变量值或配置文件。无相关依赖时填“无”。" />
      <div className={s.fields}>
        <label className={s.field}>作业名称<Input aria-label="作业名称" value={v.name} maxLength={80} onChange={e => set({ name: e.target.value })} /></label>
        <label className={s.field}>作业负责人<Input aria-label="作业负责人" value={v.owner} maxLength={80} onChange={e => set({ owner: e.target.value })} /></label>
        <div className={s.field}>交付类型<Select aria-label="交付类型" value={v.recipe} options={options(recipes)} onChange={recipe => set({ recipe })} /></div>
      </div>
      <div className={s.row}><strong className={s.grow}>公开输入 · {v.parameters.length} / 12</strong>
        <Button disabled={v.parameters.length >= 12} onClick={() => set({ parameters: [...v.parameters, { name: '', kind: 'text' }] })}>添加公开参数</Button>
      </div>
      {v.parameters.map((p, i) => <div key={i} className={s.fields}>
        <Input aria-label={'参数名 ' + (i + 1)} placeholder="FLAVOR" maxLength={40} value={p.name} onChange={e => param(i, { name: e.target.value })} />
        <Select aria-label={'参数类型 ' + (i + 1)} value={p.kind} options={options({ text: '文本', integer: '整数', boolean: '布尔值' })} onChange={kind => param(i, { kind })} />
        <Button onClick={() => set({ parameters: v.parameters.filter((_, index) => index !== i) })}>移除参数</Button>
      </div>)}
      {!!v.parameters.length && <span className={s.muted}>参数名使用字母、数字和下划线，不能以数字开头。禁止敏感名称、重复名称和系统保留字。</span>}
      <div>{v.facts.map(f => <div key={f.area} className={s.row}>
        <div className={s.grow}>
          <div className={s.fields}>
            <div className={s.field}>{areas[f.area]}
              {f.area === 'credentials' ? <Select aria-label={areas[f.area]} value={f.note} options={options(purposes)}
                onChange={note => fact(f.area, { note, resolved: false })} /> :
                <Input aria-label={areas[f.area]} maxLength={160} value={f.note} placeholder="简述用途、版本或差异"
                  onChange={e => fact(f.area, { note: e.target.value, resolved: false })} />}
            </div>
            <div className={s.field}>处理方式<Select aria-label={areas[f.area] + '处理方式'} value={f.mapping}
              options={options(mappings)} onChange={mapping => fact(f.area, { mapping, resolved: false })} /></div>
          </div>
          {['rebind', 'rewrite'].includes(f.mapping) && <Checkbox aria-label={areas[f.area] + '已解决'} checked={f.resolved}
            onChange={e => fact(f.area, { resolved: e.target.checked })}>已完成{mappings[f.mapping]}并核验</Checkbox>}
          {f.mapping === 'unsupported' && <Tag color="warning">阻止交接</Tag>}
        </div>
      </div>)}</div>
      <Capacity client={client} projectId={current.projectId} inventory={{ value: v, change: estimate => set({ estimate }) }} />
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!valid} onClick={() => submit({ ...refOf(current), action: 'save', inventory: {
          ...v, name: v.name.trim(), owner: v.owner.trim(), facts: v.facts.map(f => ({ ...f, note: f.note.trim() })),
        } })}>{compared ? '预览盘点变更' : '保存盘点'}</Button>
        <Button disabled={busy} onClick={close}>取消盘点</Button>
      </div>
    </div>
  </Panel>
}
