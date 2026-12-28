import { Button, Select } from 'antd'
import type { Client } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import { PageLink } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'

export default function GitCredential({ client, purpose, target, credentialId, version, change }: {
  client: Client; purpose: 'delivery' | 'integration'; target: string; credentialId: string; version: number
  change: (value: { credentialId: string; version: number }) => void
}) {
  const refs = useRead(client, 'vaultReferences')
  const matches = refs.data?.filter(v => v.purpose === purpose && v.kind === 'job' && v.target === target && v.state === 'active') ?? []
  return <div className={s.field}>我的可用凭据
    <Select aria-label={'选择凭据 ' + target} showSearch={{ optionFilterProp: 'label' }}
      loading={!refs.data && !refs.error} placeholder="选择后自动填写标识与版本"
      value={matches.find(v => v.credentialId === credentialId && v.version === version)?.referenceId}
      options={matches.map(v => ({ value: v.referenceId, label: (v.credentialName ? v.credentialName + ' · ' : '') + v.credentialId + ' · v' + v.version }))}
      onChange={id => {
        const item = matches.find(v => v.referenceId === id)
        if (item) change({ credentialId: item.credentialId, version: item.version })
      }} />
    <div className={s.actions}>
      <Button size="small" onClick={refs.reload}>刷新凭据</Button>
      <PageLink to="vault" label="管理凭据" newTab />
    </div>
    {!matches.length && (refs.error || refs.data) && <span className={s.muted}>暂无可见引用。需要 {purpose} · job · {target}。</span>}
  </div>
}
