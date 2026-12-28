import { Alert, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphNode, RuleSpec } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { ProjectLink } from './ProjectLink'
import s from '../../patterns/Fields.module.css'

export default function ProjectChainsHooks({ client, projectId, rule, entry, patch }: {
  client: Client; projectId: string; rule: RuleSpec; entry?: GraphNode; patch?: (value: Partial<RuleSpec>) => void
}) {
  const repos = useQuery(client, 'repositories', { id: projectId }, !!patch)
  const options = repos.data?.set.items.filter(v => v.kind !== 'sha').map(v => ({
    value: 'git.' + projectId + '.' + v.alias, label: v.alias + ' · ' + v.ref,
  })) ?? []
  const ports = entry?.parameters?.filter(v => v.kind === 'repository' && (!v.overrides?.length || v.overrides.includes('WEBHOOK'))) ?? []
  const fixed = ports.filter(p => rule.inputs?.some(i => i.name === p.name))
  return <div className={s.note}>
    {patch && <div className={s.field}>Git 推送或变更轮询
      <Select aria-label="触发仓库" value={options.find(o => o.value === rule.issuer)?.value}
        placeholder="选择分支或标签，自动填写提供方标识" options={options} loading={!repos.data && !repos.error}
        onChange={issuer => patch({ issuer })} />
      {repos.error && <Alert type="error" title={repos.error} />}
      {repos.data && !options.length && <ProjectLink project={projectId} panel="repos" label="登记跟踪分支或标签的仓库" />}
    </div>}
    <div>启用此规则后，在仓库变更入口选择同一仓库和规则，设置 Gitea 推送、发布标签筛选或定时轮询。</div>
    {ports.length > 0 && <div>接收推送提交的入口参数 · {ports.map(p => p.name).join('、')}。请在变更入口填写参数名，此处留空。</div>}
    {!!fixed.length && <Alert type="warning" title={'已固定提交的参数无法再次接收推送值 · ' + fixed.map(p => p.name).join('、')} />}
    <ProjectLink project={projectId} panel="hooks" label="配置仓库 Webhook 与轮询" />
  </div>
}
