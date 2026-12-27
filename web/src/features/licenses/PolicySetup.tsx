import { useState } from 'react'
import { Alert, Button, ConfigProvider } from 'antd'
import type { Client } from '../../api/client'
import type { ProductChange } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import Confirmation, { type Plan } from '../products/Confirmation'
import Editor from '../products/Editor'

type Props = { client: Client; id: string; done: () => Promise<void> }

// Keep the product fixed. Reuse the product editor and its review protocol,
// never the license draft, proof, or issue request.
export default function PolicySetup({ client, id, done }: Props) {
  const detail = useQuery(client, 'productDetail', { id })
  const [change, edit] = useState<ProductChange>()
  const [plan, review] = useState<Plan>()
  const { busy, run, clear, error } = useAction()
  const product = detail.data?.product
  const cancel = () => void run(done)
  if (!product || product.id !== id) return <>
    {detail.error ? <LoadState state="error" retry={detail.reload} /> : <LoadState state="loading" />}
    <Button onClick={cancel} disabled={busy}>返回签发条款</Button>
  </>
  const draft = change ?? { action: 'policy', id, revision: product.revision, features: product.features, grace: product.grace }
  return <>
    <Alert showIcon type="info" title="设置完成后返回签发条款"
      description="功能设置对该产品的所有安装生效。返回后请自行选择本次授予的权益，系统不会自动签发。" />
    {error && <Alert showIcon type="error" title={error} />}
    <ConfigProvider componentDisabled={busy}>
      <Editor draft={draft} data={detail.data} busy={busy} error={error} latest={detail.reload}
        edit={value => { clear(); if (value) edit(value); else cancel() }}
        submit={() => void run(async () => review({ change: draft, impact: await client.call('productPreview', draft) }))} />
    </ConfigProvider>
    {plan && <Confirmation client={client} detail={detail.data} plan={plan} close={() => review(undefined)}
      save={async (change, token) => {
        await client.call('productApply', { change, token })
        await done()
      }} />}
  </>
}
