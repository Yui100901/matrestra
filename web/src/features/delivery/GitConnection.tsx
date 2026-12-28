import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { Client } from '../../api/client'
import type { RepoPage, RepoSpec } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import EditorModal from '../../patterns/EditorModal'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

export const gitFailures: Record<string, string> = {
  git_client: '运行阵序的主机找不到 Git 客户端。请在该主机安装 Git，确认阵序服务账号能运行 git 命令后重试。',
  authentication: '仓库鉴权失败，请核对 SSH 私钥或 HTTPS 用户名、凭据版本和只读权限。',
  connection: '无法连接仓库。请核对地址、权限和网络。SSH 需重新核对 DNS 是否仍包含已确认的 IP，所有内网地址均须获准。',
  host_key: 'Git 服务器指纹已变化，已在认证前中止。请与仓库管理员核对主机密钥。',
}

type Props = {
  client: Client; page: RepoPage; item: RepoSpec
  choose: (value: Pick<RepoSpec, 'kind' | 'ref'>) => void
}

export default function GitConnection(props: Props) {
  const [open, show] = useState(false)
  const { page, item } = props
  const origin = page.origins.find(v => v.name === item.origin)
  if (!page.canCheckout || !page.canManage || !origin) return null
  return <>
    <Button size="small" disabled={origin.private && (!item.credentialId || !item.version)} onClick={() => show(true)}>测试连接</Button>
    {open && <Check {...props} close={() => show(false)} />}
  </>
}

function Check({ client, page, item, choose, close }: Props & { close: () => void }) {
  const [search, type] = useState('')
  const [filter, change] = useState({ query: '', refType: '', offset: 0 })
  const { data, error, reload } = useQuery(client, 'gitConnect', { projectId: page.set.projectId, origin: item.origin,
    credentialId: item.credentialId, version: item.version, ...filter })
  const find = (refType = filter.refType) => change({ query: search.trim(), refType, offset: 0 })
  const apply = (kind: string, ref: string) => { choose({ kind, ref }); close() }
  return <EditorModal title={item.origin + ' · 测试 Git 连接'} onCancel={close} footer={<div className={s.actions}>
    <Button onClick={reload} disabled={!data && !error}>重新测试</Button>
    <Button onClick={close}>关闭测试</Button>
  </div>}>
    <div className={s.stack}>
      <span className={s.muted}>仅读取远程引用，不保存项目配置、不锁定代码，也不会启动构建。</span>
      {error && <Alert type="error" title={error} description="请核对来源、项目权限、本人凭据版本和 Git SSH 内网放行范围。" />}
      {!data && !error && <LoadState state="loading" />}
      {data?.failure && <Alert type="error" title={gitFailures[data.failure] || gitFailures.connection} />}
      {data && !data.failure && <>
        <Alert type="success" showIcon title="仓库连接成功" description={'默认分支 · ' + (data.defaultBranch || '未声明')} />
        <div className={s.actions}>
          <Input aria-label="筛选远程分支或标签" className={s.grow} maxLength={160} placeholder="按名称查找分支或标签"
            value={search} onChange={e => type(e.target.value)} onPressEnter={() => find()} />
          <Button onClick={() => find()}>查找</Button>
        </div>
        <div className={s.actions}>
          {['', 'branch', 'tag'].map(v => <Button key={v} size="small" type={filter.refType === v ? 'primary' : 'default'}
            onClick={() => find(v)}>{v === 'branch' ? '分支 ' + data.branches : v === 'tag' ? '标签 ' + data.tags : '全部'}</Button>)}
        </div>
        {!data.refs.length && <span>没有匹配的引用。</span>}
        {data.refs.map(v => <div key={v.kind + '/' + v.name} className={s.row}>
          <div className={s.grow}><strong className={s.wrap}>{v.name}</strong> <code>{v.commit.slice(0, 12)}</code></div>
          <Button size="small" onClick={() => apply(v.kind, v.name)}>{v.kind === 'branch' ? '选用分支' : '选用标签'}</Button>
        </div>)}
        {(!!filter.offset || data.more) && <div className={s.actions}>
          <Button disabled={!filter.offset} onClick={() => change({ ...filter, offset: filter.offset - 50 })}>上一页</Button>
          <Button disabled={!data.more} onClick={() => change({ ...filter, offset: filter.offset + 50 })}>下一页</Button>
        </div>}
      </>}
    </div>
  </EditorModal>
}
