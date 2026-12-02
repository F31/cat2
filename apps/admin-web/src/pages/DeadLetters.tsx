import { Button, Space, Table, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { adminApi, type DeadLetter } from '../api/admin'
import { useServerTable } from '../hooks/useServerTable'
import Can from '../components/Can'

// 死信队列（p1 §6.2）：查看投递失败事件并重放（复位待投递）。
export default function DeadLetters() {
  const { rows, loading, reload } = useServerTable<DeadLetter>(async () => {
    const res = await adminApi.deadLetters()
    return { items: res.items ?? [] }
  }, [])

  const replay = async (eventId: string) => {
    try {
      await adminApi.replayDeadLetter(eventId)
      message.success('已重放')
      void reload()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '重放失败')
    }
  }

  const columns: ColumnsType<DeadLetter> = [
    { title: '事件 ID', dataIndex: 'event_id' },
    { title: 'Topic', dataIndex: 'topic' },
    { title: '发生时间', dataIndex: 'occurred_at', render: (t: string) => (t ? t.slice(0, 19).replace('T', ' ') : '') },
    {
      title: '操作',
      render: (_, r) => (
        <Can perm="ops:job:run">
          <Button size="small" type="primary" onClick={() => void replay(r.event_id)}>
            重放
          </Button>
        </Can>
      ),
    },
  ]

  return (
    <>
      <Space style={{ marginBottom: 16 }}>
        <Button onClick={() => void reload()}>刷新</Button>
      </Space>
      <Table rowKey="event_id" loading={loading} columns={columns} dataSource={rows} size="small" />
    </>
  )
}
