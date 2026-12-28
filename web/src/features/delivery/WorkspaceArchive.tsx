import type { Artifact } from '../../api/generated'
import { wholeWorkspace, workspaceDefaults } from '../../api/productPorts'
import { PageLink } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'

export const excludedWorkspace = '历史工作目录包含当前规则排除的文件。请重新锁定原提交并归档工作目录。'

export function WorkspaceArchive({ artifact, rearchive }: { artifact: Artifact; rearchive?: boolean }) {
  if (!wholeWorkspace([artifact.product])) return null
  return <div className={s.wrap}>
    <div>工作目录复用规则 · {workspaceDefaults} 额外排除 {artifact.excludePaths?.join('、') || '无'}</div>
    {rearchive && <PageLink to="projects" newTab label="重新归档工作目录"
      params={{ project: artifact.projectId, tab: 'delivery', panel: 'chains', recipe: 'BUILD_ONLY' }} />}
  </div>
}
