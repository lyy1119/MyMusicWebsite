import { Col, Form, Input, InputNumber, Modal, Row, Select } from 'antd';
import type { MediaEntry, MediaVisibility } from '../api/types';
import { VISIBILITY_OPTIONS } from '../components/mediaTags';
import type { FormInstance } from 'antd';

export interface EditFormValues {
  owner_id?: string;
  title: string;
  artist?: string;
  album?: string;
  genre?: string;
  release_year?: number | null;
  track_no?: number | null;
  description?: string;
  visibility: MediaVisibility;
  admin_note?: string;
}

interface Props {
  editing: MediaEntry | null;
  editForm: FormInstance<EditFormValues>;
  editSubmitting: boolean;
  setEditing: (entry: MediaEntry | null) => void;
  handleEditSubmit: (v: EditFormValues) => void;
  ownerOptions: { label: string; value: string }[];
  ownerLoading: boolean;
  isAdmin: boolean;
}

export function LibraryEditModal({ editing, editForm, editSubmitting, setEditing, handleEditSubmit, ownerOptions, ownerLoading, isAdmin }: Props) {
  return (
    <Modal
      title={editing ? `编辑条目：${editing.title}` : '编辑条目'}
      open={editing !== null}
      width={680}
      okText="保存"
      cancelText="取消"
      confirmLoading={editSubmitting}
      maskClosable={!editSubmitting}
      keyboard={!editSubmitting}
      onCancel={() => {
        if (!editSubmitting) setEditing(null);
      }}
      onOk={() => editForm.submit()}
    >
      <Form<EditFormValues>
        form={editForm}
        layout="vertical"
        preserve={false}
        requiredMark={false}
        onFinish={(values) => {
          void handleEditSubmit(values);
        }}
      >
        <Form.Item
          name="title"
          label="标题"
          rules={[
            { required: true, message: '请输入标题' },
            { whitespace: true, message: '标题不能为空白' },
          ]}
        >
          <Input maxLength={200} />
        </Form.Item>
        <Row gutter={16}>
          <Col span={12}>
            <Form.Item name="artist" label="艺术家">
              <Input maxLength={120} />
            </Form.Item>
          </Col>
          <Col span={12}>
            <Form.Item name="album" label="专辑">
              <Input maxLength={120} />
            </Form.Item>
          </Col>
        </Row>
        <Row gutter={16}>
          <Col span={12}>
            <Form.Item name="genre" label="流派">
              <Input maxLength={64} />
            </Form.Item>
          </Col>
          <Col span={12}>
            <Form.Item
              name="visibility"
              label="可见性"
              rules={[{ required: true, message: '请选择可见性' }]}
            >
              <Select<MediaVisibility> options={VISIBILITY_OPTIONS} />
            </Form.Item>
          </Col>
        </Row>
        <Row gutter={16}>
          <Col span={12}>
            <Form.Item name="release_year" label="发行年份">
              <InputNumber min={1900} max={2100} precision={0} style={{ width: '100%' }} />
            </Form.Item>
          </Col>
          <Col span={12}>
            <Form.Item name="track_no" label="音轨号">
              <InputNumber min={1} max={999} precision={0} style={{ width: '100%' }} />
            </Form.Item>
          </Col>
        </Row>
        {isAdmin && (
          <Form.Item
            name="owner_id"
            label="归属用户"
            extra="私有条目只有归属人（和管理员）可见；转移后原归属人将看不到该条目。"
          >
            <Select
              allowClear={false}
              showSearch
              loading={ownerLoading}
              options={ownerOptions}
              optionFilterProp="label"
              placeholder="选择条目归属的用户"
            />
          </Form.Item>
        )}
        <Form.Item name="description" label="简介">
          <Input.TextArea rows={2} maxLength={2000} showCount />
        </Form.Item>
        <Form.Item
          name="admin_note"
          label="管理备注（admin_note）"
          extra={isAdmin ? '仅管理员可写，用于内容安全备注。' : '仅管理员可编辑，当前账号请勿修改。'}
        >
          <Input.TextArea rows={2} maxLength={500} disabled={!isAdmin} />
        </Form.Item>
      </Form>
    </Modal>
  );
}
