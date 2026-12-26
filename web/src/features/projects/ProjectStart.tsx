import type { Account } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'

export default function ProjectStart({ account, from }: { account: Account; from: 'scenes' | 'delivery' }) {
  if (!account.scoped.includes('projects.read')) {
    return <NextStep kind="readonly" message="请联系管理员授予项目读取权限，再选择项目。" />
  }
  if (!account.permissions.includes('projects.create')) {
    return <NextStep kind="readonly" message="请联系管理员分配可读项目，或申请创建项目权限。"
      action={<PageLink to="projects" params={{ from }} label="前往项目工作台" />} />
  }
  return <NextStep kind="required" message="先创建项目，保存后可以带着新项目返回这里。"
    action={<><PageLink to="projects" params={{ from, create: '1' }} label="前往创建项目" />
      <PageLink to="projects" params={{ from }} label="前往项目工作台" /></>} />
}
