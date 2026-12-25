import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Flex,
  Form,
  Input,
  InputNumber,
  Select,
  Skeleton,
  Space,
  Switch,
  Typography,
} from 'antd';
import { ReloadOutlined, SaveOutlined } from '@ant-design/icons';
import { getSettings, updateSettings } from '../api/admin';
import type { SiteSettings } from '../api/types';
import { formatBytes } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { StreamLimitFields, streamDefaults, type StreamFields } from '../components/StreamLimitFields';

interface SettingsFormValues extends StreamFields {
  site_name: string;
  registration_open: boolean;
  default_upload_limit_bytes: number | null;
  gc_retention_hours: number | null;
  lyrics_encoding: string;
  guest_access_enabled: boolean;
  auto_transcode: boolean;
  loudness_target_lufs: number | null;
}

const KNOWN_KEYS = [
  ...Object.keys(streamDefaults),
  'site_name',
  'registration_open',
  'default_upload_limit_bytes',
  'gc_retention_hours',
  'lyrics_encoding',
  'guest_access_enabled',
  'auto_transcode',
  'loudness_target_lufs',
];

function toFormValues(settings: SiteSettings): SettingsFormValues {
  return {
    hls_enabled: settings.hls_enabled ?? streamDefaults.hls_enabled,
    stream_limit_enabled: settings.stream_limit_enabled ?? streamDefaults.stream_limit_enabled,
    stream_audio_burst_seconds: settings.stream_audio_burst_seconds ?? streamDefaults.stream_audio_burst_seconds,
    stream_video_burst_seconds: settings.stream_video_burst_seconds ?? streamDefaults.stream_video_burst_seconds,
    stream_audio_rate: settings.stream_audio_rate ?? streamDefaults.stream_audio_rate,
    stream_video_rate: settings.stream_video_rate ?? streamDefaults.stream_video_rate,
    site_name: typeof settings.site_name === 'string' ? settings.site_name : '',
    registration_open: settings.registration_open === true,
    default_upload_limit_bytes:
      typeof settings.default_upload_limit_bytes === 'number'
        ? settings.default_upload_limit_bytes
        : -1,
    gc_retention_hours:
      typeof settings.gc_retention_hours === 'number' ? settings.gc_retention_hours : 24,
    lyrics_encoding:
      typeof settings.lyrics_encoding === 'string' ? settings.lyrics_encoding : 'auto',
    guest_access_enabled:
      typeof settings.guest_access_enabled === 'boolean' ? settings.guest_access_enabled : true,
    auto_transcode: settings.auto_transcode !== false,
    loudness_target_lufs:
      typeof settings.loudness_target_lufs === 'number' ? settings.loudness_target_lufs : -16,
  };
}

export function SettingsPage() {
  const { message } = App.useApp();
  const [form] = Form.useForm<SettingsFormValues>();
  const [settings, setSettings] = useState<SiteSettings>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const limitValue = Form.useWatch('default_upload_limit_bytes', form);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await getSettings();
      setSettings(data);
      form.setFieldsValue(toFormValues(data));
    } catch (err) {
      setError(getErrorMessage(err, '站点设置加载失败'));
    } finally {
      setLoading(false);
    }
  }, [form]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleFinish = async (values: SettingsFormValues) => {
    // 关键：以原始对象为基底，保留后端返回但页面不认识的设置项。
    const payload: SiteSettings = {
      ...settings,
      ...values,
      site_name: values.site_name.trim(),
      lyrics_encoding: values.lyrics_encoding,
      loudness_target_lufs: values.loudness_target_lufs ?? -16,
      default_upload_limit_bytes: values.default_upload_limit_bytes ?? -1,
      gc_retention_hours: values.gc_retention_hours ?? 0,
    };

    setSaving(true);
    try {
      const updated = await updateSettings(payload);
      setSettings(updated);
      form.setFieldsValue(toFormValues(updated));
      message.success('站点设置已保存');
    } catch (err) {
      message.error(getErrorMessage(err, '保存站点设置失败'));
    } finally {
      setSaving(false);
    }
  };

  const extraKeys = Object.keys(settings).filter((key) => !KNOWN_KEYS.includes(key));

  if (loading && Object.keys(settings).length === 0) {
    return (
      <Card>
        <Skeleton active paragraph={{ rows: 6 }} />
      </Card>
    );
  }

  return (
    <Flex vertical gap={16}>
      {error ? (
        <Alert
          type="error"
          showIcon
          message="站点设置加载失败"
          description={error}
          action={
            <Button size="small" onClick={() => void load()}>
              重试
            </Button>
          }
        />
      ) : null}

      <Card
        title="站点设置"
        extra={
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>
            重新加载
          </Button>
        }
      >
        <Form<SettingsFormValues>
          form={form}
          layout="vertical"
          requiredMark={false}
          className="settings-form"
          onFinish={(values) => {
            void handleFinish(values);
          }}
        >
          <Form.Item
            name="site_name"
            label="站点名称"
            rules={[
              { required: true, message: '请输入站点名称' },
              { max: 64, message: '站点名称不能超过 64 个字符' },
            ]}
            extra="显示在站点标题、邮件与公开配置中。"
          >
            <Input placeholder="MyMusicWebsite" maxLength={64} />
          </Form.Item>

          <Form.Item
            name="registration_open"
            label="开放注册"
            valuePropName="checked"
            extra="关闭后新账号只能由管理员在用户管理中创建。"
          >
            <Switch checkedChildren="开放" unCheckedChildren="关闭" />
          </Form.Item>

          <Form.Item
            name="auto_transcode"
            label="自动转码"
            valuePropName="checked"
            extra="开启后新上传的音频会自动生成 AAC 各档位、视频会生成网页版清晰度；关闭后需手动触发重新转码。"
          >
            <Switch checkedChildren="开启" unCheckedChildren="关闭" />
          </Form.Item>

          <Form.Item
            name="default_upload_limit_bytes"
            label="默认上传配额"
            rules={[{ required: true, message: '请输入默认上传配额' }]}
            extra={`单位：字节；-1 表示无限制。当前约为 ${
              typeof limitValue === 'number' ? formatBytes(limitValue) : '—'
            }。`}
          >
            <InputNumber
              min={-1}
              precision={0}
              step={1024 * 1024}
              style={{ width: 260 }}
              placeholder="默认 -1（无限制）"
            />
          </Form.Item>

          <Form.Item
            name="guest_access_enabled"
            label="允许游客访问"
            valuePropName="checked"
            extra="开启后，未登录的游客可以通过分享链接打开「公开」的作品；「共享」的作品仍需登录。关闭则所有作品都必须登录后访问。"
          >
            <Switch checkedChildren="允许" unCheckedChildren="禁止" />
          </Form.Item>

          <Form.Item
            name="lyrics_encoding"
            label="歌词默认编码"
            extra="上传的 .lrc 文件常是 GB2312/GBK：选「自动判断」会在读取时识别编码并转成 UTF-8；单份歌词也可以在歌词库里单独指定。"
          >
            <Select
              style={{ width: 260 }}
              options={[
                { value: 'auto', label: '自动判断（推荐）' },
                { value: 'utf-8', label: 'UTF-8' },
                { value: 'gb18030', label: 'GB2312 / GBK / GB18030' },
                { value: 'big5', label: 'Big5（繁体）' },
                { value: 'utf-16le', label: 'UTF-16 LE' },
                { value: 'utf-16be', label: 'UTF-16 BE' },
              ]}
            />
          </Form.Item>

          <Form.Item
            name="loudness_target_lufs"
            label="声音平衡目标响度（LUFS）"
            rules={[{ required: true, message: '请输入目标响度' }]}
            extra="响度分析的默认目标（默认 -16 LUFS）；增益 G = 10^((目标 - 实测)/20)，前端的 GainNode 用它播放。"
          >
            <InputNumber min={-40} max={0} step={0.5} style={{ width: 260 }} placeholder="例如 -16" />
          </Form.Item>

          <Form.Item
            name="gc_retention_hours"
            label="孤儿文件保留时长"
            rules={[{ required: true, message: '请输入保留小时数' }]}
            extra="单位：小时；超过该时长且未被引用的物理文件会进入 GC 队列。"
          >
            <InputNumber min={0} precision={0} style={{ width: 260 }} placeholder="例如 24" />
          </Form.Item>

          <StreamLimitFields />

          <Form.Item>
            <Space>
              <Button
                type="primary"
                htmlType="submit"
                icon={<SaveOutlined />}
                loading={saving}
              >
                保存设置
              </Button>
              <Button disabled={saving} onClick={() => void load()}>
                放弃修改
              </Button>
            </Space>
          </Form.Item>
        </Form>

        {extraKeys.length > 0 ? (
          <Alert
            type="info"
            showIcon
            message="保留的其它设置项"
            description={
              <Typography.Text>
                以下键不在本页编辑范围内，保存时会原样回传：
                <Typography.Text code>{extraKeys.join('、')}</Typography.Text>
              </Typography.Text>
            }
          />
        ) : null}
      </Card>
    </Flex>
  );
}
