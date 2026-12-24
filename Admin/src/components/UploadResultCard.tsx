import { App, Button, Card, Descriptions, Space, Tag, Typography } from 'antd';
import { CloudUploadOutlined, CopyOutlined } from '@ant-design/icons';
import type { FileRef, StorageKind, UploadResponse } from '../api/types';
import { formatBytes } from '../utils/format';

const KIND_LABELS: Record<StorageKind, string> = {
  audio: '音频',
  video: '视频',
  image: '图片',
  lyrics: '歌词',
  other: '其他',
};

const KIND_COLORS: Record<StorageKind, string> = {
  audio: 'blue',
  video: 'purple',
  image: 'green',
  lyrics: 'orange',
  other: 'default',
};

export function KindTag({ kind }: { kind: StorageKind }) {
  return <Tag color={KIND_COLORS[kind]}>{KIND_LABELS[kind] ?? kind}</Tag>;
}

async function copyText(text: string): Promise<void> {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }

  const textarea = document.createElement('textarea');
  textarea.value = text;
  textarea.style.position = 'fixed';
  textarea.style.opacity = '0';
  document.body.appendChild(textarea);
  textarea.select();
  const copied = document.execCommand('copy');
  document.body.removeChild(textarea);
  if (!copied) throw new Error('copy failed');
}

export function UploadResultCard({
  result,
  onReset,
  onCreateEntry,
}: {
  result: UploadResponse;
  onReset: () => void;
  onCreateEntry: (file: FileRef) => void;
}) {
  const { message } = App.useApp();
  const file = result.file;

  const handleCopy = async () => {
    try {
      await copyText(file.id);
      message.success('已复制文件 ID');
    } catch {
      message.error('复制失败，请手动选择文件 ID 复制');
    }
  };

  return (
    <Card
      title={
        <Space size={8}>
          <CloudUploadOutlined style={{ color: '#52c41a' }} />
          上传完成
        </Space>
      }
      extra={
        <Space>
          <Button type="primary" onClick={() => onCreateEntry(file)}>
            创建条目
          </Button>
          <Button onClick={onReset}>上传其他文件</Button>
        </Space>
      }
    >
      <Descriptions column={{ xs: 1, sm: 1, md: 2 }} size="middle">
        <Descriptions.Item label="去重结果">
          <Tag color={result.deduplicated ? 'gold' : 'green'}>
            {result.deduplicated ? '秒传命中' : '新文件'}
          </Tag>
        </Descriptions.Item>
        <Descriptions.Item label="类型">
          <KindTag kind={file.kind} />
        </Descriptions.Item>
        <Descriptions.Item label="大小">{formatBytes(file.size_bytes)}</Descriptions.Item>
        <Descriptions.Item label="sha256（前 12 位）">
          <Typography.Text className="mono">{file.sha256.slice(0, 12)}</Typography.Text>
        </Descriptions.Item>
        <Descriptions.Item label="文件 ID" span={2}>
          <Space wrap size={8}>
            <Typography.Text className="mono">{file.id}</Typography.Text>
            <Button size="small" icon={<CopyOutlined />} onClick={() => void handleCopy()}>
              复制文件 ID
            </Button>
          </Space>
        </Descriptions.Item>
      </Descriptions>
    </Card>
  );
}
