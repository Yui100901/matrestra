import type { Client } from '../../api/client'
import Capacity, { EstimateSummary } from './Capacity'
import { useId, useState } from 'react'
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

const stages = [
  ['来源与触发', ['source', 'triggers']],
  ['运行条件', ['tools', 'identity', 'workspace', 'credentials', 'locks', 'plugins', 'dependencies']],
  ['交付', ['products', 'effects']],
  ['验证', ['checks']],
] as const

type Props = {
  client: Client; initial?: JobInventory; current: MigrationRef; busy: boolean; compared: boolean
  submit: (v: MigrationChange) => void; close: () => void; resumed?: JobInventory; park: (v: JobInventory) => void; pending: boolean
}

export default function InventoryForm({ client, initial, current, submit, busy, compared, close, resumed, park, pending }: Props) {
  const [v, edit] = useState(resumed ?? initial ?? emptyInventory)
  const [confirmed, confirm] = useState(false)
  const prefix = useId()
  const fields = [
    { id: 'name', label: '作业名称', filled: !!v.name.trim(), verify: false },
    { id: 'owner', label: '作业负责人', filled: !!v.owner.trim(), verify: false },
    ...v.facts.map(f => ({ id: f.area, label: areas[f.area], filled: !!f.note.trim(),
      verify: f.mapping === 'unsupported' || f.mapping !== 'reuse' && !f.resolved })),
  ]
  const missing = fields.filter(f => !f.filled)
  const check = fields.filter(f => f.filled && f.verify)
  const locate = (id: string) => {
    const input = document.getElementById(prefix + id)
    input?.scrollIntoView({ block: 'center' })
    input?.focus({ preventScroll: true })
  }
  const set = (part: Partial<JobInventory>) => {
    if (confirmed) confirm(false)
    edit({ ...v, ...part })
  }
  const fact = (area: string, fields: Partial<JobFact>) => set({ facts: v.facts.map(f => f.area === area ? { ...f, ...fields } : f) })
  const param = (index: number, fields: Partial<JobParameter>) => set({
    parameters: v.parameters.map((p, i) => i === index ? { ...p, ...fields } : p),
  })
  const valid = (!resumed || confirmed) && !missing.length &&
    v.parameters.every(p => /^[A-Za-z_][A-Za-z0-9_]{0,39}$/.test(p.name) &&
      !/(token|key|password|passwd|secret|credential|auth|private|^matrestra_|^repository$|^artifact$)/i.test(p.name)) &&
    new Set(v.parameters.map(p => p.name)).size === v.parameters.length
  const dirty = initial ? v !== initial : !!(resumed || v.name || v.owner || v.recipe !== 'BUILD_ONLY' || v.estimate ||
    v.parameters.length || v.facts.some(f => f.area === 'credentials' ? f.note !== 'none' : f.note || f.resolved))
  const discard = useDraft(dirty)
  return <Panel title={initial ? '修订作业盘点' : '登记自由风格作业'}>
    <div className={s.stack}>
      <Alert type="info" title="只登记简要说明和公开参数名" description="不需要 Jenkins 管理账号。不要粘贴密钥、脚本、环境变量值或配置文件。无相关依赖时填“无”。" />
      <div className={s.note}>
        <div>已填 {fields.length - missing.length} / {fields.length} · 待补 {missing.length} · 待核验 {check.length}</div>
        {[...missing, ...check].map(f => <Button key={f.id} type="link" size="small" onClick={() => locate(f.id)}>
          {f.filled ? '核验' : '补填'}{f.label}
        </Button>)}
        <div>待核验项可先保存盘点，交接前须完成核验。</div>
      </div>
      <div className={s.note}>
        <strong>分段暂存</strong>
        <div>本项目每次只暂存一份，保留 30 分钟。仅当前标签页、当前账号和空间可用，刷新或退出即丢失。</div>
        <div>仅保留简短名称、负责人、交付类型与普通依赖说明。执行身份、工作路径、凭据用途、测试与业务检查、参数、试算和核验状态均需重填。疑似敏感内容会被跳过。</div>
        <Button disabled={busy || !dirty || pending} onClick={() => park(v)}>暂存并返回</Button>
        {pending && <div>已有其他暂存，请先在列表中恢复或放弃。</div>}
      </div>
      <div className={s.fields}>
        <label className={s.field}>作业名称<Input id={prefix + 'name'} aria-label="作业名称" value={v.name} maxLength={80} onChange={e => set({ name: e.target.value })} /></label>
        <label className={s.field}>作业负责人<Input id={prefix + 'owner'} aria-label="作业负责人" value={v.owner} maxLength={80} onChange={e => set({ owner: e.target.value })} /></label>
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
      {stages.map(([title, members], index) => <section key={title} aria-label={title}>
        <strong>{index + 1} · {title}</strong>
        {v.facts.filter(f => members.some(key => key === f.area)).map(f => <div key={f.area} className={s.row}>
        <div className={s.grow}>
          <div className={s.fields}>
            <div className={s.field}>{areas[f.area]}
              {f.area === 'credentials' ? <Select id={prefix + f.area} aria-label={areas[f.area]} value={f.note} options={options(purposes)}
                onChange={note => fact(f.area, { note, resolved: false })} /> :
                <Input id={prefix + f.area} aria-label={areas[f.area]} maxLength={160} value={f.note} placeholder="简述用途、版本或差异"
                  onChange={e => fact(f.area, { note: e.target.value, resolved: false })} />}
            </div>
            <div className={s.field}>处理方式<Select aria-label={areas[f.area] + '处理方式'} value={f.mapping}
              options={options(mappings)} onChange={mapping => fact(f.area, { mapping, resolved: false })} /></div>
          </div>
          {['rebind', 'rewrite'].includes(f.mapping) && <Checkbox aria-label={areas[f.area] + '已解决'} checked={f.resolved}
            onChange={e => fact(f.area, { resolved: e.target.checked })}>已完成{mappings[f.mapping]}并核验</Checkbox>}
          {f.mapping === 'unsupported' && <Tag color="warning">阻止交接</Tag>}
        </div>
      </div>)}</section>)}
      <Capacity client={client} projectId={current.projectId} inventory={{ value: v, change: estimate => set({ estimate }) }} />
      <div className={s.actions}>
        {resumed && <Checkbox checked={confirmed} onChange={e => confirm(e.target.checked)}>
          已重新检查依赖，补录必要的公开参数、凭据用途与试算
        </Checkbox>}
        <Button type="primary" loading={busy} disabled={!valid} onClick={() => submit({ ...refOf(current), action: 'save', inventory: {
          ...v, name: v.name.trim(), owner: v.owner.trim(), facts: v.facts.map(f => ({ ...f, note: f.note.trim() })),
        } })}>{compared ? '预览盘点变更' : '保存盘点'}</Button>
        <Button disabled={busy} onClick={() => dirty ? discard(close) : close()}>取消盘点</Button>
      </div>
    </div>
  </Panel>
}
