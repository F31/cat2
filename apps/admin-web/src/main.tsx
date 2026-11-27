import React from 'react'
import ReactDOM from 'react-dom/client'
import { ConfigProvider, theme } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import { BrowserRouter } from 'react-router-dom'
import App from './App'
import ErrorBoundary from './components/ErrorBoundary'
import './index.css'

// 管理后台入口：AntD 中文 + 深色科技主题 + 路由。
ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <ConfigProvider
      locale={zhCN}
      theme={{
        algorithm: theme.darkAlgorithm,
        token: {
          colorPrimary: '#22d3ee',
          colorInfo: '#22d3ee',
          colorSuccess: '#34d399',
          colorWarning: '#fbbf24',
          colorError: '#fb7185',
          colorBgBase: '#060a13',
          colorBgContainer: '#0c1526',
          colorBgElevated: '#101c31',
          colorBorder: '#1d3554',
          colorBorderSecondary: '#152741',
          colorText: '#dbeafe',
          colorTextSecondary: '#8fa9c9',
          borderRadius: 8,
          fontFamily: "'PingFang SC','Microsoft YaHei','Noto Sans SC',system-ui,sans-serif",
        },
        components: {
          Layout: {
            bodyBg: 'transparent',
            headerBg: 'transparent',
            siderBg: 'transparent',
          },
          Menu: {
            darkItemBg: 'transparent',
            darkSubMenuItemBg: 'rgba(6,12,22,.6)',
            darkItemSelectedBg: 'rgba(34,211,238,.14)',
            darkItemSelectedColor: '#67e8f9',
            darkItemHoverBg: 'rgba(34,211,238,.08)',
            itemBorderRadius: 6,
          },
          Card: {
            colorBgContainer: 'rgba(12,21,38,.86)',
            colorBorderSecondary: 'rgba(34,211,238,.14)',
          },
          Table: {
            headerBg: '#0a1424',
            headerColor: '#9fb6d6',
            rowHoverBg: 'rgba(34,211,238,.06)',
            borderColor: '#152741',
          },
          Button: {
            primaryShadow: '0 0 18px rgba(34,211,238,.22)',
          },
        },
      }}
    >
      <BrowserRouter>
        <ErrorBoundary>
          <App />
        </ErrorBoundary>
      </BrowserRouter>
    </ConfigProvider>
  </React.StrictMode>,
)
