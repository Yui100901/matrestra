import { useState } from 'react'
import { Button, Checkbox, Modal } from 'antd'
import { allGroups, defaultGroups, readGroups, type Group, type GroupKey } from './menuLayout'
import s from './account.module.css'

// Explicit layout choices only. Do not store users, spaces, grants, routes
// or search terms. Rebuild every row from the current session on every use.
const preference = 'matrestra.menu.v1'
export function useMenuLayout() {
  const [compact, set] = useState(() => {
    try { return readGroups(sessionStorage.getItem(preference)) } catch { return defaultGroups }
  })
  function apply(groups: GroupKey[]) {
    set(groups)
    try { sessionStorage.setItem(preference, JSON.stringify(groups)) } catch { /* storage may be disabled */ }
  }
  return { compact, apply }
}

export default function MenuPreferences({ available, compact, apply, close }: {
  available: Group[]; compact: GroupKey[]; apply: (groups: GroupKey[]) => void; close: () => void
}) {
  const [selected, select] = useState(compact)
  return <Modal open centered title="导航布局" okText="应用布局" cancelText="取消" onCancel={close}
    onOk={() => { apply(selected); close() }}>
    <p>勾选使用精简布局的分组。点击入口旁的箭头可展开相关工具，也可以按原菜单名搜索。</p>
    <div className={s.presets}>
      <Button onClick={() => select(allGroups)}>全部精简</Button>
      <Button onClick={() => select([])}>恢复旧版菜单</Button>
    </div>
    <div className={s.layoutChoices} role="group" aria-label="使用精简布局">
      {available.map(({ key, title }) => <Checkbox key={key} checked={selected.includes(key)}
        onChange={e => select(e.target.checked ? [...selected, key] : selected.filter(k => k !== key))}>
        {title}
      </Checkbox>)}
    </div>
    <div className={s.layoutNote}>仅影响当前标签页的导航显示，不会更改权限或关闭正在编辑的页面。</div>
  </Modal>
}
