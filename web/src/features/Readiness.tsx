import { useEffect, useState } from 'react'
import { CheckCircleOutlined, CloudServerOutlined } from '@ant-design/icons'
import type { Health } from '../api/generated'
import { endpoints } from '../api/routes'
import { Shell } from '../patterns/Shell'
import { LoadState, PageHeader, Panel, Status } from '../ui'

export default function Readiness() {
  const [state, setState] = useState<'loading' | 'error' | 'ready'>('loading')
  useEffect(() => {
    if (state !== 'loading') return
    const controller = new AbortController()
    void fetch(endpoints.ready.path, { signal: controller.signal })
      .then(async response => {
        const data: Health = await response.json()
        if (!controller.signal.aborted) setState(response.ok && data.status === 'ready' ? 'ready' : 'error')
      })
      .catch(() => { if (!controller.signal.aborted) setState('error') })
    return () => controller.abort()
  }, [state])
  return (
    <Shell context="管理控制台" active="status" links={[
      { id: 'status', label: '服务状态', icon: <CloudServerOutlined />, href: '/console/status' },
    ]}>
      <PageHeader title="服务状态" />
      <Panel>
        {state === 'ready'
          ? <Status tone="success" icon={<CheckCircleOutlined />}>主服务已就绪</Status>
          : <LoadState state={state} retry={() => setState('loading')} />}
      </Panel>
    </Shell>
  )
}
