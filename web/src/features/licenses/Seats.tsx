import { Button } from 'antd'
import type { LicenseDetail } from '../../api/generated'
import { Panel, Status } from '../../ui'
import { at, limit } from './policy'
import s from '../../patterns/Fields.module.css'
import CopyableID from '../../patterns/CopyableID'
import styles from './Seats.module.css'

type Props = {
  data: LicenseDetail
  transfer: boolean
  reconfirm: boolean
  busy: boolean
  start: (action: string, bindingId?: string) => void
}

export default function Seats({ data, transfer, reconfirm, busy, start }: Props) {
  const { bindings, occupied, asOf, license, graceEnabled } = data
  const connected = bindings.filter(v => v.online).length
  const canReconfirm = reconfirm && license.state === 'active' && bindings.some(b => !b.reactivationRequired)
  return <Panel title="安装绑定与席位" extra={canReconfirm ?
    <Button danger disabled={busy} onClick={() => start('reconfirm')}>要求重新激活</Button> :
    <span className={s.muted}>核对于 {at(asOf)}</span>}>
    <div className={styles.totals} aria-label="席位概览">
      <div>安装绑定<strong>{bindings.length} / {limit(license.terms.bindingLimit)}</strong></div>
      <div>设备连接<strong>{connected} 台</strong></div>
      <div>实际占位<strong aria-live="polite">{occupied} / {limit(license.terms.seatLimit)} 席</strong></div>
      <div>产品宽限<strong>{graceEnabled ? '已开启' : '已关闭'}</strong></div>
    </div>
    <p className={s.muted}>连接不会自动占位。降档时优先保留连续占位最早的安装，同一时刻按绑定标识排序。</p>
    {bindings.length === 0 ? <div className={s.muted}>当前没有绑定。</div> : bindings.map(b => {
      const held = b.seatUntil > asOf
      return <article className={styles.binding} key={b.id} aria-label={'安装 ' + b.installationId}>
        <div className={styles.cells}>
          <div>
            <div>安装 <CopyableID value={b.installationId} label="复制安装编号" /></div>
            <div>绑定 <CopyableID value={b.id} label="复制绑定编号" /> · 代次 {b.generation}</div>
            <div className={s.muted}>绑定于 {at(b.boundAt)}</div>
          </div>
          <div><div className={s.muted}>设备会话</div>
            <Status tone={b.online ? 'success' : 'neutral'}>{b.online ? '已连接' : '未连接'}</Status>
          </div>
          <div>
            <div className={s.muted}>并发席位</div>
            <Status tone={b.reactivationRequired ? 'warning' : held ? 'success' : 'neutral'}>
              {b.reactivationRequired ? '待重新激活' : held ? '占位中' : '未占位'}
            </Status>
            {held && <>
              <div>起点 {at(b.seatSince)}</div>
              <div>心跳 {at(b.lastHeartbeat)}</div>
              <div>截止 {at(b.seatUntil)}</div>
            </>}
          </div>
          <div><div className={s.muted}>本地宽限</div>
            <div>{b.graceUntil > asOf ? '最晚至 ' + at(b.graceUntil) : '无有效窗口'}</div>
          </div>
        </div>
        {transfer && <div className={s.actions}>
          {license.state === 'active' && <Button disabled={busy} onClick={() => start('transfer', b.id)}>换机</Button>}
          <Button danger disabled={busy} onClick={() => start('unbind', b.id)}>解绑</Button>
        </div>}
      </article>
    })}
  </Panel>
}
