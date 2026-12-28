import { useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import { BranchesOutlined, FileTextOutlined, FolderOpenOutlined, HistoryOutlined, TagsOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { RepoBrowse, RepoPage, RepoSpec } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import EditorModal from '../../patterns/EditorModal'
import GitConnection, { gitFailures } from './GitConnection'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

type Selection = Pick<RepoSpec, 'kind' | 'ref'>
type Props = {
  client: Client; page: RepoPage; item: RepoSpec; compact?: boolean; runtime?: boolean
  use: (ref: Selection, commit: string) => void
}
const labels: Record<string, string> = { branch: '分支', tag: '标签', sha: '提交' }
const failures: Record<string, string> = {
  ...gitFailures,
  reference: '已连接仓库，但没有找到指定引用。请选择现有分支或标签。',
  changed: '当前引用已经更新。为避免混用两个版本，请刷新再查看。',
  unavailable: '无法读取指定对象，文件可能已被删除或路径不再有效。',
}

export default function RepositoryBrowser(props: Props) {
  const { page, compact } = props
  const [action, open] = useState('')
  if (!page.canCheckout) return null
  return <>
    {!compact && !props.runtime && <GitConnection client={props.client} page={page} item={props.item} choose={v => props.use(v, '')} />}
    {page.canManage && <Button size="small" onClick={() => open('refs')}>{props.runtime ? '选择分支、标签或提交' : compact ? '选择分支或标签' : '测试连接与分支'}</Button>}
    {!compact && <>
      <Button size="small" onClick={() => open('tree')}>浏览文件</Button>
      <Button size="small" onClick={() => open('commits')}>提交记录</Button>
    </>}
    {action && <Browser {...props} action={action} close={() => open('')} />}
  </>
}

function Browser({ client, page, item, action, close, use: apply, runtime }: Props & { action: string; close: () => void }) {
  const base = { projectId: page.set.projectId, revision: page.set.revision, alias: item.alias }
  const [selection, select] = useState<Selection>({ kind: item.kind, ref: item.ref })
  const [query, browse] = useState<RepoBrowse>({ ...base, action })
  const [search, type] = useState('')
  const { data, error, reload } = useQuery(client, 'repoBrowse', query)
  const refs = query.action === 'refs'
  const offset = query.offset ?? 0
  const dir = query.path ? query.path.split('/') : []
  const failure = data?.failure && failures[data.failure]
  const loading = !data && !error
  const mayChoose = page.canManage
  const lost = data?.failure === 'changed'
  function visit(action: string, path?: string, commit = data?.commit || query.commit, target = selection) {
    select(target)
    browse({ ...base, action, path, kind: target.kind, ref: target.ref, commit })
  }
  function choose(next: Selection, commit: string) {
    apply(next, commit)
    close()
  }
  const button = (value: Selection, commit = data?.commit) => mayChoose && commit && <Button size="small" onClick={() => choose(value, commit)}>
    {value.kind === 'sha' ? '固定此提交' : '选用' + labels[value.kind]}
  </Button>
  function move(by: number) {
    browse({ ...query, offset: offset + by, commit: refs ? undefined : data?.commit })
  }
  function refresh() {
    if (query.commit) browse({ ...query, commit: undefined, offset: 0 })
    else reload()
  }
  function find(refType = query.refType) { browse({ ...base, action: 'refs', query: search.trim(), refType }) }
  return <EditorModal title={item.alias + ' · 仓库浏览'} width={860} onCancel={close}
    footer={<div className={s.actions}>
      <span className={s.grow}>{runtime ? '仅用于本次锁定，不修改项目的默认引用。' : mayChoose ? '选用后回到配置草稿，保存仓库后生效。' : '仅显示项目当前绑定的引用。'}</span>
      <Button onClick={close}>关闭浏览</Button>
    </div>}>
    <div className={s.stack}>
      <div className={s.actions}>
        {mayChoose && <Button type={refs ? 'primary' : 'default'} onClick={() => find()}>分支与标签</Button>}
        <Button type={query.action === 'tree' || query.action === 'file' ? 'primary' : 'default'} onClick={() =>
          visit('tree', '', refs ? '' : data?.commit)}>文件</Button>
        <Button type={query.action === 'commits' ? 'primary' : 'default'} onClick={() =>
          visit('commits', '', refs ? '' : data?.commit)}>提交记录</Button>
        <Button onClick={refresh} disabled={loading}>刷新</Button>
      </div>
      {refs ? <>
        <div className={s.actions}>
          <Input className={s.grow} aria-label="查找分支或标签" placeholder="按名称查找分支或标签" value={search}
            maxLength={160} onChange={e => type(e.target.value)} onPressEnter={() => find()} />
          <Button disabled={loading} onClick={() => find()}>查找</Button>
        </div>
        {data && (!data.failure || data.failure === 'reference') && <div className={s.actions}>
          <Button size="small" type={!query.refType ? 'primary' : 'default'} onClick={() => find('')}>全部</Button>
          <Button size="small" type={query.refType === 'branch' ? 'primary' : 'default'} onClick={() => find('branch')}>分支 {data.branches}</Button>
          <Button size="small" type={query.refType === 'tag' ? 'primary' : 'default'} onClick={() => find('tag')}>标签 {data.tags}</Button>
          <span className={s.code}>默认分支 · {data.defaultBranch || '未声明'}</span>
        </div>}
        {data && !data.failure && <Alert type="success" title="仓库连接成功" showIcon
          description={'项目配置为' + labels[item.kind] + ' ' + item.ref + '。仅查询远程引用，未锁定代码或触发构建。'} />}
      </> : <div className={s.note}>
        <div className={s.actions}><strong>{labels[selection.kind]} · {selection.ref}</strong>
          {data && !data.failure && button(selection)}</div>
        {data?.commit && <div>版本 <CopyableID value={data.commit} label="复制浏览提交" /></div>}
        <div className={s.muted}>只读预览原始 Git 对象。不会跟随符号链接、展开子模块或下载 LFS 大文件。</div>
      </div>}
      {error && <Alert type="error" title={error} description="请核对检出权限、私库凭据和当前仓库修订。配置变化后请返回刷新版本。" />}
      {failure && <Alert type={lost ? 'warning' : 'error'} title={failure} />}
      {loading && <LoadState state="loading" />}
      {data && (refs && (!data.failure || data.failure === 'reference') ? <>
        {!data.refs.length && <span>没有匹配的分支或标签。</span>}
        {data.refs.map(v => {
          const target = { kind: v.kind, ref: v.name }
          return <div className={s.row} key={v.kind + '/' + v.name}>
            <div className={s.grow}><strong>{v.kind === 'branch' ? <BranchesOutlined /> : <TagsOutlined />} {v.name}</strong>
              {item.kind === v.kind && item.ref === v.name && <Tag color="green">当前配置</Tag>}
              <div className={s.code}>{labels[v.kind]} · {v.commit.slice(0, 12)}</div>
            </div>
            <Button size="small" onClick={() => visit('tree', '', v.commit, target)}>浏览</Button>
            <Button size="small" onClick={() => visit('commits', '', v.commit, target)}>查看提交</Button>
            {button(target, v.commit)}
          </div>
        })}
      </> : !data.failure && query.action === 'commits' ? <>
        <span className={s.muted}>沿当前分支的第一父提交查看历史记录，敏感摘要将脱敏。</span>
        {!data.commits.length && <span>没有更多提交。</span>}
        {data.commits.map(v => <div className={s.row} key={v.commit}>
          <div className={s.grow}>
            <strong><HistoryOutlined /> {v.subject || '无提交说明'}</strong>
            <div className={s.muted}>{v.author} · {new Date(v.at).toLocaleString()}</div>
            <CopyableID value={v.commit} label="复制提交编号" />
          </div>
          {mayChoose && <Button size="small" onClick={() => visit('tree', '', v.commit, { kind: 'sha', ref: v.commit })}>查看文件</Button>}
          {button({ kind: 'sha', ref: v.commit }, v.commit)}
        </div>)}
      </> : !data.failure && <>
        <div className={s.actions}>
          <Button size="small" disabled={!dir.length} onClick={() => visit('tree')}>根目录</Button>
          {dir.map((part, i) => i === dir.length - 1 ? <strong key={i}>{part}</strong> :
            <Button key={i} size="small" onClick={() => visit('tree', dir.slice(0, i + 1).join('/'))}>{part}</Button>)}
        </div>
        {query.action === 'file' ? <>
          {data.binary ? <span>二进制文件，无法预览。</span> : <>
            <span className={s.muted}>{data.truncated && '仅显示前 128 KiB。'}过长或含敏感信息的行将脱敏。</span>
            <pre className={s.wrap}>{data.content || '空文件'}</pre>
          </>}
        </> : <>
          {!data.entries.length && <span>目录为空。</span>}
          {data.entries.map(v => <div className={s.row} key={v.name}>
            <div className={s.grow}>{v.kind === 'directory' ? <FolderOpenOutlined /> : <FileTextOutlined />} {v.name}</div>
            {v.kind === 'file' && <span>{v.size.toLocaleString()} 字节</span>}
            {['file', 'directory'].includes(v.kind) ? <Button size="small" onClick={() =>
              visit(v.kind === 'file' ? 'file' : 'tree', [...dir, v.name].join('/'))}>{v.kind === 'file' ? '预览' : '打开目录'}</Button> :
              <Tag>{v.kind === 'submodule' ? '子模块' : '符号链接'}</Tag>}
          </div>)}
        </>}
      </>)}
      {!!data && (!!offset || data.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(-50)}>上一页</Button>
        <span>第 {offset / 50 + 1} 页</span>
        <Button disabled={!data.more} onClick={() => move(50)}>下一页</Button>
      </div>}
    </div>
  </EditorModal>
}
