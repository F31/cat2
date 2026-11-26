import { Component, type ErrorInfo, type ReactNode } from 'react'
import { Button, Result } from 'antd'

interface Props {
  children: ReactNode
}

interface State {
  hasError: boolean
  message: string
}

// 全局错误边界：页面级异常不再白屏，给出可恢复入口。
export default class ErrorBoundary extends Component<Props, State> {
  state: State = { hasError: false, message: '' }

  static getDerivedStateFromError(error: Error): State {
    return { hasError: true, message: error.message || '页面渲染失败' }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    // 仅保留控制台诊断，不把堆栈渲染给用户。
    console.error('admin page error', error, info.componentStack)
  }

  render() {
    if (!this.state.hasError) return this.props.children
    return (
      <Result
        status="error"
        title="页面加载失败"
        subTitle={this.state.message}
        extra={[
          <Button key="reload" type="primary" onClick={() => window.location.reload()}>
            刷新页面
          </Button>,
          <Button key="home" onClick={() => { window.location.href = '/dashboard' }}>
            返回看板
          </Button>,
        ]}
      />
    )
  }
}
