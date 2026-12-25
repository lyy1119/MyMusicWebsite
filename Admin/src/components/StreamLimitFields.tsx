import { Form, InputNumber, Switch } from 'antd';
import type { SiteSettings } from '../api/types';

export const streamDefaults = {
  stream_limit_enabled: true,
  stream_audio_burst_seconds: 10,
  stream_audio_rate: 1.2,
  stream_video_burst_seconds: 5,
  stream_video_rate: 1.5,
} satisfies SiteSettings;

export type StreamFields = Required<Pick<SiteSettings, keyof typeof streamDefaults>>;

export function StreamLimitFields() {
  const enabled = Form.useWatch('stream_limit_enabled');
  return (
    <>
      <Form.Item
        name="stream_limit_enabled"
        label="限制播放预读"
        valuePropName="checked"
        extra="起播时快速发送指定秒数的数据，随后按文件平均码率的倍数传输。保存后对新请求生效，下载不受影响。"
      >
        <Switch />
      </Form.Item>
      {(['audio', 'video'] as const).map((kind) => {
        const label = kind === 'audio' ? '音频' : '视频';
        return (
          <div key={kind}>
            <Form.Item
              name={`stream_${kind}_burst_seconds`}
              label={`${label}起播缓冲（秒）`}
              rules={[{ type: 'integer', required: true, min: 1, max: 60, message: '请输入 1 到 60 的整数' }]}
            >
              <InputNumber min={1} max={60} precision={0} disabled={!enabled} />
            </Form.Item>
            <Form.Item
              name={`stream_${kind}_rate`}
              label={`${label}传输倍率`}
              rules={[{ type: 'number', required: true, min: 1, max: 5, message: '请输入 1 到 5 之间的数值' }]}
            >
              <InputNumber min={1} max={5} step={0.1} disabled={!enabled} />
            </Form.Item>
          </div>
        );
      })}
    </>
  );
}
