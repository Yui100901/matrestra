import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphRecord, RuleSpec } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { Review } from '../../patterns/Review'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { mappings } from './artifactBuilds'
import { dependencyText, presetRef } from './FlowPresetLibrary'
import type { ChainScope } from './ProjectScope'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; project: ChainScope; base: GraphRecord; reload: () => Promise<void> }
export default function PresetRuleImport({ client, project, base, reload }: Props) {
  const [open, expand] = useState(false)
  const [id, choose] = useState('')
  const [pending, review] = useState<{ spec: RuleSpec; requestId: string }>()
  const [notice, show] = useState('')
  const action = useAction()
  const library = useQuery(client, 'flowPresets', { id: project.id }, open)
  const options = library.data?.filter(p => p.dependencies)
  const info = options?.find(p => p.id === id)
  const query = useQuery(client, 'flowPresetRules', {
    target: { id: base.id, version: base.latest }, preset: info ? presetRef(info) : { projectId: project.id, id: '', revision: 0 },
  }, !!info)
  const selected = pending && query.data?.includes(pending.spec) ? pending.spec : undefined
  function confirm() {
    if (!selected || !info || !pending) return
    void action.run(async () => {
      const result = await client.call('graphRuleApply', { preset: presetRef(info), requestId: pending.requestId,
        change: { id: '', revision: 0, action: 'publish', spec: selected } })
      if (result.enabled || result.spec.graphId !== base.id || result.spec.version !== base.latest)
        throw new Error('请刷新并核对规则状态。')
      review(undefined)
      show('已导入停用规则。请核对后再手动启用。')
      query.reload()
      await reload()
    })
  }
  return <details className={s.note} open={open} onToggle={e => expand(e.currentTarget.open)}>
    <summary>从项目预设导入上游规则</summary>
    <div className={s.stack}>
      <span>只匹配已发布的相同入口和本项目最新上游。规则单独保存，默认停用。</span>
      <Select aria-label="选择规则预设" placeholder="选择带上游关联的预设" loading={open && !library.data && !library.error}
        showSearch={{ optionFilterProp: 'label' }} value={info?.id} onChange={v => { choose(v); show(''); action.clear() }}
        options={options?.map(p => ({ value: p.id, label: p.name + ' · 预设修订 ' + p.revision }))}
        notFoundContent="暂无包含上游关联的可见预设" />
      {notice && <Alert type="success" title={notice} />}
      {(library.error || query.error || (!selected && action.error)) && <Alert type="error" title={library.error || query.error || action.error} />}
      {!notice && query.data?.length === 0 && <span>没有可导入的规则。请检查路径、服务修订、授权和上游版本，或查看是否已配置相同规则。</span>}
      {query.data?.map((spec, index) => <div key={index} className={s.row}>
        <div className={s.grow}>{dependencyText(spec, project)}</div>
        <Button size="small" onClick={() => { action.clear(); review({ spec, requestId: newRequestId() }) }}>核对关联</Button>
      </div>)}
      {selected && info && <Review open title="核对上游规则" action="导入停用规则" disabled={action.busy} error={action.error}
        close={() => { if (!action.busy) { action.clear(); review(undefined) } }} confirm={confirm}>
        <strong>{info.name} · 预设修订 {info.revision} → {base.name} · v{base.latest}</strong>
        <div>{dependencyText(selected, project)}</div>
        {mappings(selected).map(m => <div key={m.parameter}>产物 {m.end}.{m.output} → {selected.entry}.{m.parameter}</div>)}
        {!!selected.cooldownSeconds && <div>冷却 {selected.cooldownSeconds} 秒</div>}
        <span>仅创建停用规则，不会启动执行链。</span>
      </Review>}
    </div>
  </details>
}
