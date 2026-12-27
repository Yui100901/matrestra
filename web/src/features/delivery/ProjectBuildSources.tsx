import { Alert, Button } from 'antd'
import type { ProjectService } from '../../api/generated'
import type { Client } from '../../api/client'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

export default function ProjectBuildSources({ client, projectId, services, script, change }: {
  client: Client; projectId: string; services: ProjectService[]; script: string; change: (value: string) => void
}) {
  const repos = useQuery(client, 'repositories', { id: projectId })
  const entries = repos.data?.set.items
  // Keep the injected absolute path and the optional literal subdirectory
  // separate. A pasted path must never turn into shell substitutions.
  const choices = services.flatMap(service => (service.repositories ?? []).flatMap((r, i) => {
    const repo = entries?.find(item => item.alias === r.alias)
    if (!repo || r.path === '.') return []
    const subdir = r.path.replaceAll("'", "'\\''")
    const line = 'cd "$MATRESTRA_REPO_' + r.alias.toUpperCase() + '_DIR"/\'' + subdir + "'\n"
    return [{ id: service.service + '/' + r.alias, name: service.name, primary: !i,
      directory: repo.directory + '/' + r.path, line }]
  }))
  const active = choices.find(row => script.startsWith(row.line))
  const directory = active?.directory || entries?.find(v => script.startsWith('cd "$MATRESTRA_REPO_' + v.alias.toUpperCase() + '_DIR"'))?.directory || entries?.[0]?.directory
  const rest = active ? script.slice(active.line.length) : script.replace(/^cd "\$MATRESTRA_REPO_[A-Z][A-Z_0-9]*_DIR"\n/, '')
  return <div className={s.note}>
    <div className={s.actions}>
      <strong className={s.grow}>工作目录与仓库</strong>
      <PageLink to="projects" label="项目仓库" params={{ project: projectId, tab: 'delivery', panel: 'repos' }} newTab />
      <Button size="small" onClick={repos.reload}>刷新仓库</Button>
    </div>
    {repos.error && <Alert type="warning" title={repos.error} />}
    {entries?.map(item => {
      const key = 'MATRESTRA_REPO_' + item.alias.toUpperCase()
      const line = 'cd "$' + key + '_DIR"\n'
      const selected = script.startsWith(line)
      return <div className={s.row} key={item.alias}>
        <div className={s.grow}>
          <strong>{item.alias}</strong> · {item.ref} → {item.directory}
          <div className={s.code}>路径 ${key}_DIR · 提交 ${key}_COMMIT</div>
        </div>
        <Button size="small" onClick={() => change((selected ? '' : line) + rest)}>
          {selected ? '取消切换目录' : '从此目录构建'}
        </Button>
      </div>
    })}
    {choices.map(item => <div className={s.row} key={item.id}>
      <div className={s.grow}>
        <strong>{item.name}</strong> · {item.primary ? '主仓库' : '依赖'}
        <div className={s.code}>{item.directory}</div>
      </div>
      <Button size="small" onClick={() => change((active?.line === item.line ? '' : item.line) + rest)}>
        {active?.line === item.line ? '取消切换目录' : '从服务目录构建'}
      </Button>
    </div>)}
    <div className={s.muted}>{directory
      ? '选择后在脚本开头插入 cd，需为构建节点绑定仓库提交。产物路径始终相对于工作目录，例如 ' + directory + '/dist。'
      : '脚本默认从 $MATRESTRA_WORKSPACE 运行。需要源码时请先登记仓库，再为节点绑定提交。'}</div>
  </div>
}
