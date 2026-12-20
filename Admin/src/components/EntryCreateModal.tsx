import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Alert,
  App,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Tag,
} from 'antd';
import { createEntry, previewEntry } from '../api/entries';
import { listFiles } from '../api/files';
import type {
  CreateMediaEntryRequest,
  FileRef,
  MediaEntry,
  MediaEntryPreview,
  MediaKind,
  MediaVisibility,
  StorageKind,
} from '../api/types';
import { formatBytes, formatDuration } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import {
  DETECT_SOURCE_LABELS,
  EntryKindTag,
  QualityTag,
  VISIBILITY_OPTIONS,
} from './mediaTags';

const FILE_KIND_LABELS: Record<StorageKind, string> = {
  audio: '音频',
  video: '视频',
  image: '图片',
  lyrics: '歌词',
  other: '其他',
};

/** 只有音频/视频能成为媒资条目。 */
function isEntrySourceKind(kind: StorageKind): boolean {
  return kind === 'audio' || kind === 'video';
}

function detectKind(
  file: FileRef | undefined,
  preview: MediaEntryPreview | null,
): MediaKind | undefined {
  if (preview) return preview.detected.kind;
  if (!file) return undefined;
  if (file.kind === 'video') return 'mv';
  if (file.kind === 'audio') return 'song';
  return undefined;
}

function trimmedOrUndefined(value: string | undefined | null): string | undefined {
  const trimmed = value?.trim();
  return trimmed ? trimmed : undefined;
}

function fileDisplayName(file: FileRef): string {
  return file.original_name?.trim() || `未命名（${file.id.slice(0, 8)}）`;
}

export interface EntryCreateModalProps {
  open: boolean;
  /** 上传页带入的 file_id：打开时自动选中并触发 preview 预填。 */
  initialFileId?: string | null;
  onCancel: () => void;
  /** 创建成功回调，由父组件负责关闭 Modal 并刷新列表。 */
  onCreated?: (entry: MediaEntry) => void;
}

interface EntryFormValues {
  file_id: string;
  title: string;
  artist?: string;
  album?: string;
  genre?: string;
  release_year?: number | null;
  track_no?: number | null;
  description?: string;
  visibility: MediaVisibility;
}

/**
 * 新建媒资条目（手动 + 上传页带入文件两种入口共用同一个表单）。
 * 选中文件后调用 /api/media/entries/preview 预填元数据，已识别信息以 Descriptions 展示。
 */
export function EntryCreateModal({
  open,
  initialFileId,
  onCancel,
  onCreated,
}: EntryCreateModalProps) {
  const { message } = App.useApp();
  const [form] = Form.useForm<EntryFormValues>();

  const [files, setFiles] = useState<FileRef[]>([]);
  const [filesLoading, setFilesLoading] = useState(false);
  const [preview, setPreview] = useState<MediaEntryPreview | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);

  const selectedFileId = Form.useWatch('file_id', form);
  // 快速切换文件时忽略过期的识别结果
  const previewSeqRef = useRef(0);

  const loadFiles = useCallback(async () => {
    setFilesLoading(true);
    try {
      const data = await listFiles(1, 100);
      setFiles(Array.isArray(data.items) ? data.items : []);
    } catch (err) {
      setFiles([]);
      message.error(getErrorMessage(err, '文件列表加载失败'));
    } finally {
      setFilesLoading(false);
    }
  }, [message]);

  const loadPreview = useCallback(
    async (fileId: string): Promise<MediaEntryPreview | null> => {
      const seq = previewSeqRef.current + 1;
      previewSeqRef.current = seq;
      setPreviewLoading(true);
      try {
        const data = await previewEntry(fileId);
        if (seq !== previewSeqRef.current) return null;
        setPreview(data);
        return data;
      } catch (err) {
        if (seq !== previewSeqRef.current) return null;
        setPreview(null);
        message.error(getErrorMessage(err, '文件识别失败'));
        return null;
      } finally {
        if (seq === previewSeqRef.current) setPreviewLoading(false);
      }
    },
    [message],
  );

  const applyDetected = useCallback(
    (data: MediaEntryPreview) => {
      const { detected } = data;
      form.setFieldsValue({
        title: detected.title ?? '',
        artist: detected.artist ?? '',
        album: detected.album ?? '',
        genre: detected.genre ?? '',
        release_year: detected.release_year,
        track_no: detected.track_no,
      });
    },
    [form],
  );

  // 每次打开都重置：识别结果、文件下拉与表单值都不跨次复用。
  useEffect(() => {
    if (!open) return;

    previewSeqRef.current += 1;
    setPreview(null);
    setPreviewLoading(false);
    form.resetFields();
    // 新建条目默认公开共享（可改为仅用户 / 私人）
    form.setFieldsValue({ visibility: 'global' });
    void loadFiles();

    if (initialFileId) {
      form.setFieldValue('file_id', initialFileId);
      void (async () => {
        const data = await loadPreview(initialFileId);
        if (data) applyDetected(data);
      })();
    }
  }, [open, initialFileId, form, loadFiles, loadPreview, applyDetected]);

  const handleFileChange = async (fileId: string) => {
    setPreview(null);
    const data = await loadPreview(fileId);
    if (data) applyDetected(data);
  };

  const fileOptions = useMemo(() => {
    const options = files.map((file) => {
      const name = fileDisplayName(file);
      return {
        value: file.id,
        label: `${name} · ${formatBytes(file.size_bytes)} · ${FILE_KIND_LABELS[file.kind] ?? file.kind}`,
        title: name,
        disabled: !isEntrySourceKind(file.kind),
      };
    });

    // 上传页刚传完的文件可能不在「我上传的文件」首屏里，补一条占位选项避免只显示 uuid。
    if (selectedFileId && !files.some((file) => file.id === selectedFileId)) {
      const previewFile = preview?.file.id === selectedFileId ? preview.file : undefined;
      const name = previewFile ? fileDisplayName(previewFile) : `已选文件（${selectedFileId.slice(0, 8)}）`;
      options.unshift({
        value: selectedFileId,
        label: previewFile ? `${name} · ${formatBytes(previewFile.size_bytes)}` : name,
        title: name,
        disabled: false,
      });
    }

    return options;
  }, [files, selectedFileId, preview]);

  const handleSubmit = async (values: EntryFormValues) => {
    const file =
      files.find((item) => item.id === values.file_id) ??
      (preview?.file.id === values.file_id ? preview.file : undefined);
    const kind = detectKind(file, preview);

    const payload: CreateMediaEntryRequest = {
      file_id: values.file_id,
      visibility: values.visibility ?? 'global',
    };
    if (kind) payload.kind = kind;

    const title = trimmedOrUndefined(values.title);
    if (title) payload.title = title;
    const artist = trimmedOrUndefined(values.artist);
    if (artist) payload.artist = artist;
    const album = trimmedOrUndefined(values.album);
    if (album) payload.album = album;
    const genre = trimmedOrUndefined(values.genre);
    if (genre) payload.genre = genre;
    const description = trimmedOrUndefined(values.description);
    if (description) payload.description = description;
    if (typeof values.release_year === 'number') payload.release_year = values.release_year;
    if (typeof values.track_no === 'number') payload.track_no = values.track_no;

    setSubmitting(true);
    try {
      const entry = await createEntry(payload);
      message.success(`条目「${entry.title}」已创建`);
      onCreated?.(entry);
    } catch (err) {
      message.error(getErrorMessage(err, '创建条目失败'));
    } finally {
      setSubmitting(false);
    }
  };

  const detected = preview?.detected;

  return (
    <Modal
      title="新建条目"
      open={open}
      width={680}
      okText="创建"
      cancelText="取消"
      confirmLoading={submitting}
      maskClosable={!submitting}
      keyboard={!submitting}
      onCancel={() => {
        if (!submitting) onCancel();
      }}
      onOk={() => form.submit()}
    >
      <Form<EntryFormValues>
        form={form}
        layout="vertical"
        preserve={false}
        requiredMark={false}
        onFinish={(values) => {
          void handleSubmit(values);
        }}
      >
        <Form.Item
          name="file_id"
          label="源文件"
          extra="只列出我上传的文件；选中后会自动识别标题、艺术家等元数据。"
          rules={[
            { required: true, message: '请选择源文件' },
            {
              validator: async (_, value: string | undefined) => {
                if (!value) return;
                const file = files.find((item) => item.id === value);
                if (file && !isEntrySourceKind(file.kind)) {
                  throw new Error('只能基于音频或视频文件创建条目');
                }
              },
            },
          ]}
        >
          <Select<string>
            showSearch
            optionFilterProp="label"
            placeholder="选择要创建条目的音频或视频文件"
            loading={filesLoading}
            options={fileOptions}
            notFoundContent={filesLoading ? '加载中…' : '还没有上传过文件'}
            onChange={(value) => {
              void handleFileChange(value);
            }}
          />
        </Form.Item>

        {previewLoading && (
          <Alert type="info" showIcon message="正在识别文件元数据…" style={{ marginBottom: 16 }} />
        )}

        {!previewLoading && detected && preview && (
          <Descriptions
            size="small"
            bordered
            column={2}
            style={{ marginBottom: 16 }}
            items={[
              {
                key: 'source',
                label: '识别来源',
                children: (
                  <Tag color={detected.source === 'none' ? 'default' : 'cyan'}>
                    {DETECT_SOURCE_LABELS[detected.source] ?? detected.source}
                  </Tag>
                ),
              },
              { key: 'kind', label: '推断类型', children: <EntryKindTag kind={detected.kind} /> },
              { key: 'duration', label: '时长', children: formatDuration(detected.duration_ms) },
              {
                key: 'bitrate',
                label: '码率',
                children: detected.bitrate_kbps ? `${detected.bitrate_kbps} kbps` : '—',
              },
              { key: 'codec', label: '编码', children: detected.codec ?? '—' },
              {
                key: 'quality',
                label: '推断音质',
                children: detected.quality ? <QualityTag quality={detected.quality} /> : '—',
              },
              { key: 'cover', label: '内嵌封面', children: detected.has_cover ? '有' : '无' },
              {
                key: 'file',
                label: '源文件',
                span: 2,
                children: `${fileDisplayName(preview.file)}（${formatBytes(preview.file.size_bytes)}）`,
              },
            ]}
          />
        )}

        <Form.Item
          name="title"
          label="标题"
          rules={[
            { required: true, message: '请输入标题' },
            { whitespace: true, message: '标题不能为空白' },
          ]}
        >
          <Input placeholder="歌曲名 / MV 名称" maxLength={200} />
        </Form.Item>

        <Form.Item name="artist" label="艺术家">
          <Input maxLength={120} placeholder="可选" />
        </Form.Item>

        <Form.Item name="album" label="专辑">
          <Input maxLength={120} placeholder="可选" />
        </Form.Item>

        <Form.Item name="genre" label="流派">
          <Input maxLength={64} placeholder="可选，如 Rock" />
        </Form.Item>

        <Form.Item name="release_year" label="发行年份">
          <InputNumber min={1900} max={2100} precision={0} style={{ width: '100%' }} placeholder="可选" />
        </Form.Item>

        <Form.Item name="track_no" label="音轨号">
          <InputNumber min={1} max={999} precision={0} style={{ width: '100%' }} placeholder="可选" />
        </Form.Item>

        <Form.Item name="description" label="简介">
          <Input.TextArea rows={2} maxLength={2000} showCount placeholder="可选" />
        </Form.Item>

        <Form.Item
          name="visibility"
          label="可见性"
          rules={[{ required: true, message: '请选择可见性' }]}
        >
          <Select<MediaVisibility> options={VISIBILITY_OPTIONS} />
        </Form.Item>
      </Form>
    </Modal>
  );
}
