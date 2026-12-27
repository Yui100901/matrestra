import { Alert, Button, Input, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ServiceRepository } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'

export function validServicePath(path: string) {
  const candidate = path.trim()
  return !candidate || candidate === '.' || candidate.split('/').every(part =>
    !!part && part === part.trim() && !/[\\:\u0000-\u001f\u007f]/.test(part) && !part.endsWith('.') &&
    !['.git', '.lfsconfig'].includes(part.toLowerCase()))
}

export default function ServiceRepositories({ client, projectId, rows, update }: {
  client: Client; projectId: string; rows: ServiceRepository[]; update: (rows: ServiceRepository[]) => void
}) {
  const source = useQuery(client, 'repositories', { id: projectId })
  const items = source.data?.set.items
  const available = items?.filter(item => !rows.some(v => v.alias === item.alias)) || []
  return <div className={s.stack}>
    <div className={s.actions}>
      <strong>关联仓库</strong>
      <PageLink to="projects" params={{ project: projectId, panel:'repos', tab:'delivery' }} label="项目仓库" newTab />
      <Button size="small" onClick={source.reload}>刷新仓库</Button>
    </div>
    {source.error && <Alert type="warning" title={source.error} />}
    <Select aria-label="添加服务仓库" showSearch={{ optionFilterProp:'label' }} loading={!items && !source.error}
      value={null} placeholder={items && !items.length ? '项目暂无仓库，可稍后再关联' : available.length ? '可选，添加主仓库或依赖仓库' : '没有更多仓库'}
      disabled={!available.length} options={available.map(r => ({ label:r.alias + ' · ' + r.directory, value:r.alias }))}
      onChange={alias => alias && update([...rows, { alias, path:'.' }])} />
    {rows.map((row, i) => {
      const found = items?.find(v => v.alias === row.alias)
      const valid = validServicePath(row.path)
      return <div className={s.row} key={row.alias}>
        <div className={s.grow}>
          <Tag color={i ? undefined : 'blue'}>{i ? '依赖' : '主仓库'}</Tag>
          <strong>{row.alias}</strong> {found?.directory}
          {items && !found && <div role="alert">仓库关联已失效，请移除后重新选择。</div>}
          <label className={s.field}>仓库内子目录
            <Input aria-label={row.alias + ' 子目录'} value={row.path} placeholder="根目录 ." status={!valid ? 'error' : undefined}
              onChange={e => update(rows.map((v, j) => j === i ? { ...v, path:e.target.value } : v))} />
          </label>
          {!valid && <div role="alert">请使用仓库内相对目录，例如 apps/web，根目录填 .</div>}
        </div>
        {!!i && <Button size="small" onClick={() => update([row, ...rows.filter(v => v !== row)])}>设为主仓库</Button>}
        <Button size="small" aria-label={'移除仓库 ' + row.alias} onClick={() => update(rows.filter(v => v !== row))}>移除</Button>
      </div>
    })}
    {!!rows.length && <span className={s.muted}>构建脚本中可按服务选择工作目录。运行时的提交由执行图确定。</span>}
  </div>
}
