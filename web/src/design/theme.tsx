import { type PropsWithChildren, useSyncExternalStore } from 'react'
import { App, ConfigProvider, type ThemeConfig } from 'antd'
import { LoadingOutlined } from '@ant-design/icons'
import zhCN from 'antd/locale/zh_CN'
import './theme.css'
import s from './theme.module.css'

const touch = matchMedia('(any-pointer: coarse), (max-width: 600px)')
const subscribe = (fn: () => void) => {
  touch.addEventListener('change', fn)
  return () => touch.removeEventListener('change', fn)
}

export function Design({ children }: PropsWithChildren) {
  const largeTargets = useSyncExternalStore(subscribe, () => touch.matches)
  const theme: ThemeConfig = {
    token: {
      colorPrimary: '#08685e',
      colorInfo: '#08685e',
      colorInfoBg: '#eff9f6',
      colorInfoBorder: '#b4ddd1',
      colorWarningBg: '#fff8e8',
      colorWarningBorder: '#f1d69d',
      colorErrorBg: '#fff2f0',
      colorErrorBorder: '#f2c4be',
      colorSuccessBg: '#eff9f4',
      colorSuccessBorder: '#b8e0cf',
      colorLink: '#08685e',
      colorText: '#192736',
      colorTextSecondary: '#506173',
      colorTextDescription: '#506173',
      colorTextTertiary: '#506173',
      colorTextPlaceholder: '#627286',
      colorSuccess: '#0a6b50',
      colorWarning: '#884400',
      colorError: '#b02632',
      colorBorder: '#bdc8d2',
      colorBgLayout: '#f5f7fa',
      fontFamily: 'var(--font)',
      fontSize: 14,
      controlHeight: largeTargets ? 44 : 36,
      borderRadius: 7,
    },
    components: {
      Button: { primaryShadow: 'none', defaultShadow: 'none' },
      Modal: { titleFontSize: 18, contentBg: '#fff', headerBg: '#fff', footerBg: '#fff' },
    },
  }
  return (
    <ConfigProvider locale={zhCN} theme={theme} modal={{ className: s.dialog, styles: { mask: { backgroundColor: 'rgba(15, 27, 40, .48)' } } }}
      button={{ autoInsertSpace: false, loadingIcon: <LoadingOutlined aria-hidden="true" /> }}>
      <App>{children}</App>
    </ConfigProvider>
  )
}
