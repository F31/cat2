import { Button, Result } from 'antd'
import { useNavigate } from 'react-router-dom'

/** 统一的 403 页：无权限时不再渲染空白页面，也不再让后端 403 以"空表格"的形式出现。 */
export default function Forbidden({ path }: { path?: string }) {
  const navigate = useNavigate()
  return (
    <Result
      status="403"
      title="没有访问权限"
      subTitle={path ? `当前账号无权访问 ${path}，如需开通请联系超级管理员。` : '当前账号无权访问该页面。'}
      extra={
        <Button type="primary" onClick={() => navigate('/dashboard', { replace: true })}>
          返回看板
        </Button>
      }
    />
  )
}
