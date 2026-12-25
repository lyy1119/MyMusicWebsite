import { useTablePage } from '../hooks/useTablePage';
import { useCallback, useEffect, useRef, useState } from 'react';
import {
  App,
  Button,
  Card,
  Empty,
  Flex,
  Form,
  Input,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import {
  DeleteOutlined,
  PictureOutlined,
  PlusOutlined,
  ReloadOutlined,
  SyncOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  batchDeleteEntries,
  deleteEntry,
  extractCover,
  extractMeta,
  getEntry,
  listEntries,
  updateEntry,
} from '../api/entries';
import { backfillCovers, computeLoudness, generateHls, triggerTranscode } from '../api/admin';
import { listUsers } from '../api/users';
import type {
  MediaEntry,
  MediaEntrySummary,
  MediaKind,
  MediaVisibility,
  UpdateMediaEntryRequest,
} from '../api/types';
import { useAuth } from '../auth/useAuth';
import { EntryCreateModal } from '../components/EntryCreateModal';
import {
  KIND_FILTER_OPTIONS,
  EntryKindTag,
  EntryStatusTag,
  PlaybackTags,
  VISIBILITY_OPTIONS,
  VisibilityTag,
} from '../components/mediaTags';
import { formatDateTime, formatDuration } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { LibraryDetails, CoverThumb } from '../components/LibraryDetails';
import { LibraryEditModal, type EditFormValues } from '../components/LibraryEditModal';

const DEFAULT_PAGE_SIZE = 20;
const SORT = '-created_at';

export function LibraryPage() {
  const { message } = App.useApp();
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';

  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(DEFAULT_PAGE_SIZE);
  const [keyword, setKeyword] = useState('');
  const [query, setQuery] = useState('');
  const [kind, setKind] = useState<MediaKind | undefined>();
  const [visibility, setVisibility] = useState<MediaVisibility | undefined>();

  // 详情抽屉
  const [detailId, setDetailId] = useState<string | null>(null);
  const [detail, setDetail] = useState<MediaEntry | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);

  // 新建条目（与上传页共用同一个组件）
  const [createOpen, setCreateOpen] = useState(false);

  // 编辑
  const [editing, setEditing] = useState<MediaEntry | null>(null);
  // 管理员可把条目分配给指定用户；这里缓存一份用户列表供下拉选择
  const [transcoding, setTranscoding] = useState(false);
  const [covering, setCovering] = useState(false);
  const [packaging, setPackaging] = useState(false);
  const [forcing, setForcing] = useState(false);
  const [loudnessBusy, setLoudnessBusy] = useState(false);
  const [extractingCover, setExtractingCover] = useState(false);
  const [extractingMeta, setExtractingMeta] = useState(false);
  // 多选与批量删除
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [batchDeleting, setBatchDeleting] = useState(false);
  const [ownerOptions, setOwnerOptions] = useState<{ label: string; value: string }[]>([]);
  const [ownerLoading, setOwnerLoading] = useState(false);
  const [editSubmitting, setEditSubmitting] = useState(false);
  const [editForm] = Form.useForm<EditFormValues>();

  const readPage = useCallback(() => listEntries({
      page,
      page_size: pageSize,
      q: query || undefined,
      kind,
      visibility,
      sort: SORT,
    }), [page, pageSize, query, kind, visibility]);
  const { items: entries, total, loading, refresh: fetchEntries } =
    useTablePage(readPage, '媒资库加载失败');

  const refreshList = useCallback(async () => {
    if (entries.length === 1 && page > 1) {
      setPage(page - 1);
      return;
    }
    await fetchEntries();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [entries.length, page, fetchEntries]);

  const editRequest = useRef(0);
  useEffect(() => () => { editRequest.current++; }, []);

  // 抽屉打开时读取最新详情。
  useEffect(() => {
    if (!detailId) return;

    let alive = true;
    setDetailLoading(true);
    setDetail(null);
    getEntry(detailId)
      .then((data) => {
        if (alive) setDetail(data);
      })
      .catch((err) => {
        if (!alive) return;
        message.error(getErrorMessage(err, '条目详情加载失败'));
        setDetailId(null);
      })
      .finally(() => {
        if (alive) setDetailLoading(false);
      });

    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [detailId]);

  useEffect(() => {
    if (!editing) return;
    editForm.setFieldsValue({
      owner_id: editing.owner_id,
      title: editing.title,
      artist: editing.artist ?? '',
      album: editing.album ?? '',
      genre: editing.genre ?? '',
      release_year: editing.release_year,
      track_no: editing.track_no,
      description: editing.description ?? '',
      visibility: editing.visibility,
      admin_note: editing.admin_note ?? '',
    });
  }, [editing, editForm]);

  const closeDetail = () => {
    setDetailId(null);
    setDetail(null);
  };

  const loadOwnerOptions = useCallback(async () => {
    if (!isAdmin || ownerOptions.length > 0) return;
    setOwnerLoading(true);
    try {
      const data = await listUsers({ page: 1, page_size: 100 });
      setOwnerOptions(
        data.items.map((u) => ({
          label: `${u.handle}${u.display_name ? `（${u.display_name}）` : ''} · ${u.role}`,
          value: u.id,
        })),
      );
    } catch {
      // 下拉加载失败不阻塞编辑，保持为空即可
    } finally {
      setOwnerLoading(false);
    }
  }, [isAdmin, ownerOptions.length]);

  // 已有 MV 若源编码浏览器不支持（如 HEVC/mkv），批量转出 H.264 版本
  const handleBatchDelete = async () => {
    if (selectedIds.length === 0) return;
    setBatchDeleting(true);
    try {
      const res = await batchDeleteEntries(selectedIds);
      if (res.skipped.length > 0) {
        message.warning(`已删除 ${res.deleted} 条，${res.skipped.length} 条未能删除`);
      } else {
        message.success(`已删除 ${res.deleted} 条`);
      }
      setSelectedIds([]);
      void fetchEntries();
    } catch (err) {
      message.error(getErrorMessage(err, '批量删除失败'));
    } finally {
      setBatchDeleting(false);
    }
  };

  const handleBackfillCovers = async () => {
    setCovering(true);
    try {
      const res = await backfillCovers();
      if (res.queued > 0) {
        message.success(`已排队 ${res.queued} 个封面任务，稍后刷新查看`);
      } else {
        message.info('没有需要补封面的条目');
      }
    } catch (err) {
      message.error(getErrorMessage(err, '触发失败'));
    } finally {
      setCovering(false);
    }
  };

  // 计算响度增益：勾选了条目就只算所选，否则算全部
  const handleComputeLoudness = async () => {
    setLoudnessBusy(true);
    try {
      const res = await computeLoudness(selectedIds.length > 0 ? selectedIds : undefined);
      message.success(
        `已开始计算 ${res.queued} 个条目的响度增益${selectedIds.length > 0 ? '（所选）' : '（全部）'}，完成后刷新查看`,
      );
    } catch (err) {
      message.error(getErrorMessage(err, '触发失败'));
    } finally {
      setLoudnessBusy(false);
    }
  };

  const handlePackage = async () => {
    if (!selectedIds.length || packaging) return;
    setPackaging(true);
    try {
      const { queued, entries } = await generateHls(selectedIds);
      message.info(`已为 ${entries} 个条目排队 ${queued} 个任务，可在任务队列查看进度`);
    } catch (err) {
      message.error(getErrorMessage(err, '生成 M3U8 失败'));
    } finally {
      setPackaging(false);
    }
  };

  // 强制重转：只作用于所选条目（不会全库重转）
  const handleForceTranscode = async () => {
    if (selectedIds.length === 0) {
      message.warning('请先勾选要强制重转的条目');
      return;
    }
    setForcing(true);
    try {
      const res = await triggerTranscode(true, selectedIds);
      message.success(
        `已为所选 ${res.entries ?? selectedIds.length} 个条目排队 ${res.queued} 个重转任务（MV 网页版 + 歌曲音质阶梯）`,
      );
    } catch (err) {
      message.error(getErrorMessage(err, '触发失败'));
    } finally {
      setForcing(false);
    }
  };

  const handleTranscodeMissing = async () => {
    setTranscoding(true);
    try {
      const res = await triggerTranscode(false, selectedIds);
      if (res.queued > 0) {
        message.success(`已排队 ${res.queued} 个转码任务，稍后刷新查看`);
      } else {
        message.info('没有需要补转码的条目');
      }
    } catch (err) {
      message.error(getErrorMessage(err, '触发转码失败'));
    } finally {
      setTranscoding(false);
    }
  };

  // 从源文件提取封面 / meta（管理后台）
  const handleExtractCover = async () => {
    if (!detail) return;
    setExtractingCover(true);
    try {
      const updated = await extractCover(detail.id);
      setDetail((current) => current?.id === updated.id ? updated : current);
      message.success('已从源文件提取封面');
      await fetchEntries();
    } catch (err) {
      message.error(getErrorMessage(err, '提取封面失败'));
    } finally {
      setExtractingCover(false);
    }
  };

  const handleExtractMeta = async () => {
    if (!detail) return;
    setExtractingMeta(true);
    try {
      const updated = await extractMeta(detail.id);
      setDetail((current) => current?.id === updated.id ? updated : current);
      message.success('已从源文件重新提取 meta 信息');
      await fetchEntries();
    } catch (err) {
      message.error(getErrorMessage(err, '提取 meta 失败'));
    } finally {
      setExtractingMeta(false);
    }
  };

  const openEdit = async (record: MediaEntrySummary) => {
    const request = ++editRequest.current;
    try {
      const full = await getEntry(record.id);
      if (request !== editRequest.current) return;
      setEditing(full);
      void loadOwnerOptions();
    } catch (err) {
      if (request === editRequest.current) message.error(getErrorMessage(err, '条目详情加载失败'));
    }
  };

  const openEditFromDetail = () => {
    if (!detail) return;
    editRequest.current++;
    const full = detail;
    closeDetail();
    setEditing(full);
  };

  const handleEditSubmit = async (values: EditFormValues) => {
    if (!editing) return;

    const patch: UpdateMediaEntryRequest = {};
    const title = values.title.trim();
    if (title !== editing.title) patch.title = title;

    const artist = values.artist?.trim() ?? '';
    if (artist !== (editing.artist ?? '')) patch.artist = artist;

    const album = values.album?.trim() ?? '';
    if (album !== (editing.album ?? '')) patch.album = album;

    const genre = values.genre?.trim() ?? '';
    if (genre !== (editing.genre ?? '')) patch.genre = genre;

    const description = values.description?.trim() ?? '';
    if (description !== (editing.description ?? '')) patch.description = description;

    if (values.visibility !== editing.visibility) patch.visibility = values.visibility;

    const releaseYear = typeof values.release_year === 'number' ? values.release_year : null;
    if (releaseYear !== null && releaseYear !== editing.release_year) {
      patch.release_year = releaseYear;
    }

    const trackNo = typeof values.track_no === 'number' ? values.track_no : null;
    if (trackNo !== null && trackNo !== editing.track_no) {
      patch.track_no = trackNo;
    }

    const adminNote = values.admin_note?.trim() ?? '';
    if (adminNote !== (editing.admin_note ?? '')) patch.admin_note = adminNote;

    // 归属转移只对管理员开放
    if (isAdmin && values.owner_id && values.owner_id !== editing.owner_id) {
      patch.owner_id = values.owner_id;
    }

    if (Object.keys(patch).length === 0) {
      message.info('没有需要保存的修改');
      setEditing(null);
      return;
    }

    setEditSubmitting(true);
    try {
      const updated = await updateEntry(editing.id, patch);
      message.success(`条目「${updated.title}」已更新`);
      setEditing(null);
      await fetchEntries();
    } catch (err) {
      message.error(getErrorMessage(err, '更新条目失败'));
    } finally {
      setEditSubmitting(false);
    }
  };

  const handleDelete = async (record: MediaEntrySummary) => {
    try {
      await deleteEntry(record.id);
      message.success(`条目「${record.title}」已删除`);
      await refreshList();
    } catch (err) {
      message.error(getErrorMessage(err, '删除条目失败'));
    }
  };

  const columns: TableProps<MediaEntrySummary>['columns'] = [
    {
      title: '封面',
      key: 'cover',
      width: 84,
      render: (_, record) => (
        <CoverThumb entry={record} size="small" />
      ),
    },
    {
      title: '标题',
      dataIndex: 'title',
      key: 'title',
      width: 260,
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Space size={6} wrap>
            <Typography.Text strong ellipsis className="ellipsis-cell">
              {record.title}
            </Typography.Text>
            {record.status !== 'ready' && <EntryStatusTag status={record.status} />}
          </Space>
          <Typography.Text type="secondary" className="cell-secondary">
            {[record.artist, record.album].filter(Boolean).join(' · ') || '—'}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '类型',
      dataIndex: 'kind',
      key: 'kind',
      width: 120,
      render: (_, record) => (
        <Space size={4} wrap>
          <EntryKindTag kind={record.kind} />
          {record.has_mv && <Tag color="geekblue">含 MV</Tag>}
        </Space>
      ),
    },
    {
      title: '播放档位 / M3U8',
      dataIndex: 'qualities',
      key: 'qualities',
      width: 210,
      render: (_, record) => <PlaybackTags entry={record} />,
    },
    {
      title: '时长',
      dataIndex: 'duration_ms',
      key: 'duration_ms',
      width: 100,
      render: (value: number | null) => formatDuration(value),
    },
    {
      title: '可见性',
      dataIndex: 'visibility',
      key: 'visibility',
      width: 100,
      render: (value: MediaVisibility) => <VisibilityTag visibility={value} />,
    },
    {
      title: '播放次数',
      dataIndex: 'play_count',
      key: 'play_count',
      width: 100,
      render: (value: number) => value ?? 0,
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 160,
      render: (value: number) => formatDateTime(value),
    },
    {
      title: '操作',
      key: 'actions',
      width: 190,
      fixed: 'right',
      render: (_, record) => (
        <Space size={0}>
          <Button type="link" size="small" onClick={() => setDetailId(record.id)}>
            详情
          </Button>
          <Button type="link" size="small" onClick={() => void openEdit(record)}>
            编辑
          </Button>
          <Popconfirm
            title="删除条目"
            description={`确定删除「${record.title}」吗？删除后关联文件由后台延迟清理。`}
            okText="删除"
            cancelText="取消"
            okButtonProps={{ danger: true }}
            onConfirm={() => {
              void handleDelete(record);
            }}
          >
            <Button type="link" size="small" danger>
              删除
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  return (
    <Card>
      <Flex justify="space-between" align="center" wrap="wrap" gap={12} className="table-toolbar">
        <Space wrap>
          <Input.Search
            value={keyword}
            placeholder="搜索标题 / 艺术家 / 专辑"
            allowClear
            style={{ width: 260 }}
            onChange={(event) => {
              const value = event.target.value;
              setKeyword(value);
              if (!value && query) {
                setQuery('');
                setPage(1);
              }
            }}
            onSearch={(value) => {
              setQuery(value.trim());
              setPage(1);
            }}
          />
          <Select<MediaKind>
            allowClear
            placeholder="全部类型"
            style={{ width: 120 }}
            value={kind}
            options={KIND_FILTER_OPTIONS}
            onChange={(value) => {
              setKind(value);
              setPage(1);
            }}
          />
          <Select<MediaVisibility>
            allowClear
            placeholder="全部可见性"
            style={{ width: 130 }}
            value={visibility}
            options={VISIBILITY_OPTIONS}
            onChange={(value) => {
              setVisibility(value);
              setPage(1);
            }}
          />
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void fetchEntries()}>
            刷新
          </Button>
          {selectedIds.length > 0 && (
            <Popconfirm
              title={`删除选中的 ${selectedIds.length} 个条目？`}
              description="条目会进入回收站，保留期结束后自动清理文件。"
              okText="删除"
              okButtonProps={{ danger: true }}
              cancelText="取消"
              onConfirm={() => void handleBatchDelete()}
            >
              <Button danger icon={<DeleteOutlined />} loading={batchDeleting}>
                删除所选（{selectedIds.length}）
              </Button>
            </Popconfirm>
          )}
          {isAdmin && (
            <>
              <Button
                icon={<SyncOutlined />}
                loading={transcoding}
                onClick={() => void handleTranscodeMissing()}
              >
                补齐转码（MV + 歌曲）{selectedIds.length > 0 ? `（所选 ${selectedIds.length}）` : ''}
              </Button>
              <Popconfirm
                title={`为所选 ${selectedIds.length} 个条目生成 M3U8？`}
                description="为已有播放档位创建单文件 HLS。仅有源文件时先生成播放副本。需要额外磁盘空间，原件不变。"
                disabled={!selectedIds.length || packaging}
                onConfirm={handlePackage}
                okText="生成"
                cancelText="取消"
              >
                <Button loading={packaging} disabled={!selectedIds.length}>生成 M3U8</Button>
              </Popconfirm>
              <Popconfirm
                title={`强制重转所选 ${selectedIds.length} 个条目？`}
                description="只作用于表格中勾选的条目：MV 重新编码网页版清晰度（1080p/720p/480p）；歌曲生成 AAC 和 FLAC 副本，每档转码后立即生成 M3U8，再处理下一档。转码失败保留旧档，封装失败可用 Range 播放。原始文件不受影响。"
                okText="开始"
                cancelText="取消"
                disabled={selectedIds.length === 0}
                onConfirm={() => void handleForceTranscode()}
              >
                <Button
                  icon={<ThunderboltOutlined />}
                  loading={forcing}
                  disabled={selectedIds.length === 0}
                >
                  强制重转{selectedIds.length > 0 ? `（${selectedIds.length}）` : ''}
                </Button>
              </Popconfirm>
              <Button
                icon={<PictureOutlined />}
                loading={covering}
                onClick={() => void handleBackfillCovers()}
              >
                补齐封面
              </Button>
              <Popconfirm
                title={
                  selectedIds.length > 0
                    ? `计算所选 ${selectedIds.length} 个条目的响度增益？`
                    : '计算全部条目的响度增益？'
                }
                description="用 ffmpeg 做响度分析（所选条目取最低音质文件，其它情况各取最低档可播文件），按目标响度换算增益。后台逐个处理。"
                okText="开始"
                cancelText="取消"
                onConfirm={() => void handleComputeLoudness()}
              >
                <Button icon={<ThunderboltOutlined />} loading={loudnessBusy}>
                  计算响度增益
                </Button>
              </Popconfirm>
            </>
          )}
        </Space>

        <Space>
          <Typography.Text type="secondary">共 {total} 条</Typography.Text>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>
            新建条目
          </Button>
        </Space>
      </Flex>

      <Table<MediaEntrySummary>
        rowKey="id"
        rowSelection={{
          selectedRowKeys: selectedIds,
          onChange: (keys) => setSelectedIds(keys as string[]),
          preserveSelectedRowKeys: true,
        }}
        columns={columns}
        dataSource={entries}
        loading={loading}
        scroll={{ x: 1450 }}
        locale={{
          emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无匹配的媒资条目" />,
        }}
        pagination={{
          current: page,
          pageSize,
          total,
          showSizeChanger: true,
          pageSizeOptions: [10, 20, 50, 100],
          showTotal: (count, range) => `第 ${range[0]}-${range[1]} 条 / 共 ${count} 条`,
          onChange: (nextPage, nextPageSize) => {
            if (nextPageSize !== pageSize) {
              setPageSize(nextPageSize);
              setPage(1);
            } else {
              setPage(nextPage);
            }
          },
        }}
      />

      <EntryCreateModal
        open={createOpen}
        onCancel={() => setCreateOpen(false)}
        onCreated={() => {
          setCreateOpen(false);
          // 新条目 created_at 最新，回到第一页才能看到
          if (page !== 1) setPage(1);
          else void fetchEntries();
        }}
      />

      <LibraryDetails
        detail={detail}
        detailId={detailId}
        detailLoading={detailLoading}
        closeDetail={closeDetail}
        extractingCover={extractingCover}
        extractingMeta={extractingMeta}
        handleExtractCover={handleExtractCover}
        handleExtractMeta={handleExtractMeta}
        openEditFromDetail={openEditFromDetail}
      />
      <LibraryEditModal
        editing={editing}
        editForm={editForm}
        editSubmitting={editSubmitting}
        setEditing={setEditing}
        handleEditSubmit={handleEditSubmit}
        ownerOptions={ownerOptions}
        ownerLoading={ownerLoading}
        isAdmin={isAdmin}
      />
    </Card>
  );
}
