import { Checkbox, Input, Select } from 'antd'
import type { RepoTrigger } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

export function triggerSelection(v: RepoTrigger) {
  if (v.method === 'poll') return v.buildOnFirstObservation ? '首次检查即触发，之后仅在提交变化时触发' : '首次只记录基线，之后按提交变化触发'
  const p = v.tagPattern
  if (!p) return '仅仓库配置的分支或标签'
  if (p === '*') return '全部标签'
  if (p === 'SEMVER') return '语义版本标签'
  return '标签前缀 · ' + p.slice(0, -1)
}

export function invalidPattern(pattern?: string) {
  if (pattern == null || pattern === '*' || pattern === 'SEMVER') return false
  if (!pattern.endsWith('*') || pattern.startsWith('refs/')) return true
  const sample = pattern.slice(0, -1) + 'x'
  return !/^[a-zA-Z0-9_][a-zA-Z0-9_./+-]{0,159}$/.test(sample) || sample.includes('..') ||
    sample.split('/').some(v => !v || v.startsWith('.') || v.endsWith('.lock'))
}

type Props = { value: RepoTrigger; canSelect: boolean; disabled: boolean; change: (v: Partial<RepoTrigger>) => void }

export default function TriggerSelection({ value, canSelect, disabled, change }: Props) {
  if (value.method === 'poll') return <div className={s.stack}>
    <Checkbox checked={!!value.buildOnFirstObservation} disabled={disabled}
      onChange={e => change({ buildOnFirstObservation: e.target.checked })}>首次轮询也触发执行链</Checkbox>
    <span className={s.muted}>启用或更新绑定后重新检查。{triggerSelection(value)}。</span>
  </div>
  const pattern = value.tagPattern
  const selector = pattern == null ? 'exact' : pattern === '*' ? 'any' : pattern === 'SEMVER' ? 'semver' : 'prefix'
  const modes: Record<string, string | undefined> = { exact: undefined, any: '*', semver: 'SEMVER', prefix: '' }
  return <div className={s.stack}>
    <div className={s.fields}>
      <div className={s.field}>接收哪些 Git 变更
        <Select aria-label="接收哪些 Git 变更" value={selector} disabled={disabled} options={[
          { value: 'exact', label: '仓库配置的分支或标签' },
          { value: 'any', label: '全部标签', disabled: !canSelect },
          { value: 'prefix', label: '指定标签前缀', disabled: !canSelect },
          { value: 'semver', label: '语义版本标签', disabled: !canSelect },
        ]} onChange={v => change({ tagPattern: modes[v] })}/>
      </div>
      {selector === 'prefix' && <label className={s.field}>标签前缀
        <Input aria-label="标签前缀" disabled={disabled || !canSelect} value={pattern?.slice(0, -1)} maxLength={159}
          placeholder="如 release/，无需输入星号" onChange={e => change({ tagPattern: e.target.value ? e.target.value + '*' : '' })}/>
      </label>}
    </div>
    {invalidPattern(pattern) && <span role="alert">请输入有效的标签前缀，不含 refs/、通配符或空格。</span>}
    {!canSelect && <span className={s.muted}>选择其他标签需有本项目的仓库配置权限。</span>}
    {selector !== 'exact' && <span className={s.muted}>
      {selector === 'semver' && '例如 v1.2.3、1.2.3-rc.1 或 1.2.3+build.7。'}
      只接收匹配标签的创建或推送，手动构建仍沿用原仓库配置。
    </span>}
  </div>
}
