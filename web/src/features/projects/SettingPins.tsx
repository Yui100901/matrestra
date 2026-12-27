import { Button } from 'antd'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import type { SettingPinsProps } from '../packages/core'
import s from '../../patterns/Fields.module.css'

const display = (kind: string, value: string) => kind === 'boolean' ? value === 'true' ? '开启' : '关闭' : value

export default function SettingPins({ client, pins }: SettingPinsProps) {
  const { links } = useNavigation()
  const allowed = links.some(v => v.id === 'settings' || v.id === 'projects')
  const refs = pins.map(v => v.port.setting!)
  const { data, error, reload } = useQuery(client, 'settingPins', { refs }, allowed)
  if (!allowed) return <div className={s.note}>已固定配置。请申请对应范围的配置读取权限后核对取值。</div>
  return <section className={s.note} aria-label="入口固定配置">
    <div className={s.actions}><strong>入口固定配置</strong>
      <Button size="small" disabled={!data && !error} onClick={reload}>重新核对版本</Button></div>
    {error ? '无法读取配置，请检查查看权限后重试。' : !data ? '正在核对配置…' :
      pins.map(({ entry, port }, i) => {
        const ref = port.setting!
        const item = data.items.find(v => v.id === ref.id && v.version === ref.version && v.kind === port.kind)
        const label = entry + ' · ' + (port.label || port.name) + (port.label ? ' (' + port.name + ')' : '')
        if (!item) return <div key={i}>{label} · 固定 v{ref.version}，版本不可用或无权读取。</div>
        const scope = item.environmentName ? '项目 ' + item.projectName + ' / 环境 ' + item.environmentName :
          item.projectName ? '项目 ' + item.projectName : '空间默认'
        return <div key={i} className={s.row}>
          <div className={s.grow}>
            <strong>{label}</strong>
            <div>{scope} · {item.name}</div>
            <div className={s.wrap}>使用固定 v{item.version} · {display(item.kind, item.value)}</div>
            {item.latestVersion > item.version &&
              <div className={s.wrap}>最新 v{item.latestVersion} · {display(item.kind, item.latestValue)}{item.value === item.latestValue ? '（值相同）' : '（尚未采用）'}</div>}
          </div>
        </div>
      })}
    {data?.items.some(v => v.latestVersion > v.version) &&
      <div>新版不会自动生效。请在入口节点点「查看或切换配置」，选用后保存草稿，重新预检并发布。</div>}
  </section>
}
