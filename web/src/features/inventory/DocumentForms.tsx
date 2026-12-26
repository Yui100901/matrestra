import { useState } from 'react'
import { Alert, Button, Input, Pagination, Select } from 'antd'
import type { Client } from '../../api/client'
import type { Resource, ResourceDocument, ResourceDocumentRef } from '../../api/generated'
import { encodeFile } from '../../patterns/file'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; item: Resource; done: (notice: string) => void; back: () => void }

export function reference({ resource, id, version }: ResourceDocument): ResourceDocumentRef {
  return { resource, id, version }
}

export function DocumentEditor({ client, item, prior, done, back }: Props & { prior?: ResourceDocument }) {
  const [title, rename] = useState(prior?.title ?? '')
  const [note, write] = useState(prior?.note ?? '')
  const [change, describe] = useState('')
  const [file, attach] = useState<File>()
  const action = useAction()
  const dirty = !!file || !!change || title !== (prior?.title ?? '') || note !== (prior?.note ?? '')
  const discard = useDraft(dirty)
  const invalid = file && (!file.size || file.size > 512 * 1024 || !/\.(txt|md|pdf|jpe?g|png)$/i.test(file.name))
  const ready = title.trim() && change.trim() && (note.trim() || file || prior?.file) && !invalid
  function save() {
    if (!ready) return
    void action.run(async () => {
      const content = file ? encodeFile(new Uint8Array(await file.arrayBuffer())) : ''
      const result = await client.call('resourceSaveDocument', {
        resource: item.id, revision: item.revision, id: prior?.id ?? '', version: prior?.version ?? 0,
        title: title.trim(), note: note.trim(), change: change.trim(), file: file?.name ?? '', content,
      })
      done('已保存「' + result.title + '」第 ' + result.version + ' 版')
    })
  }
  return <div className={s.stack}>
    <strong>{prior ? '从第 ' + prior.version + ' 版更新' : '新增文档'}</strong>
    <div className={s.note}>只上传普通文档。不要在说明或附件中写入密码、令牌或私钥。<PageLink to="vault" label="管理凭据" /></div>
    <label className={s.field}>文档标题<Input aria-label="文档标题" value={title} maxLength={80} onChange={e => rename(e.target.value)} /></label>
    <label className={s.field}>文字说明<Input.TextArea aria-label="文字说明" rows={3} maxLength={1200} value={note}
      onChange={e => write(e.target.value)} placeholder="说明和附件至少填写一项" /></label>
    <label className={s.field}>附件<input type="file" aria-label="附件" accept=".txt,.md,.png,.jpg,.jpeg,.pdf"
      onChange={e => attach(e.target.files?.[0])} /></label>
    <span className={s.muted}>支持 TXT、Markdown、PNG、JPEG、PDF，最大 512 KiB。图片最多 800 万像素。</span>
    {prior?.file && <span>不选择新文件将沿用「{prior.file}」。原文件仍保存在历史版本中。</span>}
    {invalid && <Alert type="error" title="请选择非空、格式符合要求且不超过 512 KiB 的文件" />}
    <label className={s.field}>本次修改说明<Input aria-label="本次修改说明" maxLength={160} value={change}
      onChange={e => describe(e.target.value)} placeholder={prior ? '例如，补充端子编号' : '例如，首次归档接线图'} /></label>
    {action.error && <Alert type="error" title={action.error} description="请核对当前版本、附件内容和文件名，清除可能包含凭据的文字。" />}
    <div className={s.actions}>
      <Button disabled={action.busy} onClick={() => {
        if (dirty) discard(back, '返回将丢失未保存的文档说明和附件。', '放弃并返回')
        else back()
      }}>取消编辑</Button>
      <Button type="primary" loading={action.busy} disabled={!ready} onClick={save}>保存版本</Button>
    </div>
  </div>
}

export function PinEditor({ client, item, done, back }: Props) {
  const [keyword, type] = useState('')
  const [offset, page] = useState(0)
  const [resource, select] = useState('')
  const limit = 20
  const list = useQuery(client, 'catalogSearch', { keyword: keyword.trim(), includeRetired: false, kind: '', offset, limit })
  const choices = list.data?.items.filter(v => v.id !== item.id && list.data?.documentTargets?.includes(v.id))
  const docs = useQuery(client, 'resourceDocuments', { resource }, !!resource)
  const active = docs.data?.versions.filter(v => !v.archived)
  const action = useAction()
  function pin(v: ResourceDocument) {
    void action.run(async () => {
      await client.call('resourcePin', { ...reference(v), destination: item.id, revision: item.revision })
      done('已引用「' + v.title + '」第 ' + v.version + ' 版')
    })
  }
  return <div className={s.stack}>
    <strong>引用其他资源的文档</strong>
    <span>原文档更新后仍保留所选版本。读者需要同时拥有两项资源的文档查看权限。</span>
    <label className={s.field}>搜索来源资源<Input aria-label="搜索来源资源" value={keyword} maxLength={128}
      onChange={e => { type(e.target.value); page(0); select('') }} /></label>
    <label className={s.field}>来源资源<Select aria-label="来源资源" placeholder="选择可读的其他资源"
      loading={!list.data && !list.error} value={resource || undefined} onChange={select}
      options={choices?.map(v => ({ value: v.id, label: v.name + ' · ' + v.id }))} /></label>
    {choices?.length === 0 && <span>本页没有可引用的其他资源。请更换关键词或翻页。</span>}
    {list.data && <Pagination simple hideOnSinglePage total={list.data.total} pageSize={limit} current={offset / limit + 1}
      onChange={n => { select(''); page((n - 1) * limit) }} />}
    {active?.length === 0 && <span>该资源还没有可用文档。</span>}
    {active?.map(v => <div className={s.row} key={v.id + v.version}>
      <div className={s.grow}><strong>{v.title} · 第 {v.version} 版</strong><div>{v.change}</div><div>{v.file}</div></div>
      <Button type="primary" disabled={action.busy} onClick={() => pin(v)}>引用此版</Button>
    </div>)}
    {(list.error || docs.error || action.error) && <Alert type="error" title={list.error || docs.error || action.error} />}
    <Button disabled={action.busy} onClick={back}>返回文档列表</Button>
  </div>
}
