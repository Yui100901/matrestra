import type { ProjectDetail } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'

const panels = { repos: '项目仓库', builds: '构建配置', wizard: '项目向导', artifacts: '产物台账', deploy: '跨机部署' }
export function DeliveryLink({ project, panel }: { project: string; panel: keyof typeof panels }) {
  return <PageLink to="delivery" params={{ project, panel }} label={'前往' + panels[panel]} />
}

export function ServerSetup({ detail, purpose }: { detail: ProjectDetail; purpose: '构建' | '部署' }) {
  const project = detail.project.id
  return <NextStep kind="required" message={
    (!detail.environments.length ? '先创建项目环境。' : '尚无可用于自动化的服务器引用。') +
    '请在项目工作台关联服务器节点，选择自动化用途并保留摘要字段。核验 SSH 主机指纹后，由管理员配置' + purpose + '主机策略。'}
    action={<>
      <PageLink to="projects" params={{ project, from: 'delivery' }} label="前往项目工作台" />
      <PageLink to="nodes" label="查看节点清单" />
      <PageLink to="ssh" label="核对 SSH 接入" />
    </>} />
}
