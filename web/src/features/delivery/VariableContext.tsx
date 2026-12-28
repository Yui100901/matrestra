import { useContext, useState } from 'react'
import { Button } from 'antd'
import type { Client } from '../../api/client'
import type { ProjectUse } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { VariableScope } from '../projects/VariableScope'
import s from '../../patterns/Fields.module.css'

export function VariableContext({ client, machine, deploy = false }: {
  client: Client; machine: ProjectUse; deploy?: boolean
}) {
  const { environments, settings } = useContext(VariableScope)
  const { projectId, environment } = machine
  const env = environments.find(e => e.id === environment)
  const [open, expand] = useState(false)
  const preview = useQuery(client, 'projectSettings', { projectId, environment }, !!env && settings && open)
  const stage = deploy ? '部署' : '构建'
  if (!env) return null
  return <div className={s.note}>
    <div className={s.actions}>
      <strong>{stage}环境 · {env.name}</strong>
      {settings && <>
        <Button size="small" aria-expanded={open} onClick={() => expand(!open)}>{open ? '收起' : '预览'}{stage}变量</Button>
        <PageLink to="projects" params={{ project: projectId, tab: 'settings', environment }} label={'管理' + stage + '变量'} newTab />
      </>}
    </div>
    {deploy ? '部署时将可读变量写入版本目录的 .env。服务需自行加载该文件。' :
      '构建脚本自动获得可读变量，可直接使用 "$PORT" 等写法。'}
    {open && settings && <div role="status">
      {preview.error ? '无法读取变量，请检查项目权限。' : !preview.data ? '正在读取…' :
        !preview.data.values.length ? '当前环境没有可注入的变量。' : <>
          {preview.data.values.map(v => <div key={v.name} className={s.code}>
            {deploy ? v.name : '$' + v.name} · {v.environment ? '环境' : v.projectId ? '项目' : '全局'} · v{v.version}
          </div>)}
          仅预览变量名，以执行账号的权限为准。
        </>}
    </div>}
    {open && settings && <div>执行链另行绑定的集合变量按固定版本注入，优先于此处的同名变量。</div>}
  </div>
}
