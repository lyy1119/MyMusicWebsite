import { useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Form,
  Input,
  Spin,
  Tabs,
  Typography,
} from 'antd';
import {
  CheckCircleOutlined,
  LockOutlined,
  LoginOutlined,
  MailOutlined,
  SoundOutlined,
  SafetyCertificateOutlined,
} from '@ant-design/icons';
import { Navigate, useNavigate } from 'react-router-dom';
import { requestLoginCode } from '../api/auth';
import type { LoginRequest } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { getErrorMessage } from '../utils/problem';

interface CodeFormValues {
  email: string;
  code: string;
}

interface PasswordFormValues {
  identity: string;
  password: string;
}

const RESEND_SECONDS = 60;

export function LoginPage() {
  const { login, user, loading } = useAuth();
  const { message } = App.useApp();
  const navigate = useNavigate();

  const [tab, setTab] = useState<'code' | 'password'>('code');
  const [countdown, setCountdown] = useState(0);
  const [sending, setSending] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [codeForm] = Form.useForm<CodeFormValues>();
  const [passwordForm] = Form.useForm<PasswordFormValues>();

  useEffect(() => {
    if (countdown <= 0) return;
    const timer = window.setTimeout(() => setCountdown((value) => value - 1), 1000);
    return () => window.clearTimeout(timer);
  }, [countdown]);

  if (loading) {
    return (
      <div className="login-loading">
        <Spin size="large" />
      </div>
    );
  }

  if (user) {
    return <Navigate to="/" replace />;
  }

  const handleSendCode = async () => {
    let email = '';
    try {
      const values = await codeForm.validateFields(['email']);
      email = values.email.trim();
    } catch {
      return;
    }

    setSending(true);
    try {
      await requestLoginCode(email);
      message.success('验证码已发送，请查收邮箱');
      setCountdown(RESEND_SECONDS);
    } catch (error) {
      message.error(getErrorMessage(error, '验证码发送失败'));
    } finally {
      setSending(false);
    }
  };

  const performLogin = async (payload: LoginRequest) => {
    setSubmitting(true);
    try {
      await login(payload);
      message.success('登录成功');
      navigate('/', { replace: true });
    } catch (error) {
      message.error(getErrorMessage(error, '登录失败'));
    } finally {
      setSubmitting(false);
    }
  };

  const codePane = (
    <Form<CodeFormValues>
      form={codeForm}
      layout="vertical"
      size="large"
      requiredMark={false}
      onFinish={(values) => {
        void performLogin({
          type: 'email_code',
          identity: values.email.trim(),
          credential: values.code.trim(),
        });
      }}
    >
      <Form.Item
        name="email"
        label="邮箱"
        rules={[
          { required: true, message: '请输入邮箱' },
          { type: 'email', message: '请输入有效的邮箱地址' },
        ]}
      >
        <Input
          prefix={<MailOutlined />}
          placeholder="admin@example.com"
          autoComplete="email"
          suffix={
            <Button
              type="link"
              size="small"
              className="send-code-button"
              loading={sending}
              disabled={countdown > 0}
              onClick={() => {
                void handleSendCode();
              }}
            >
              {countdown > 0 ? `${countdown}s 后重发` : '发送验证码'}
            </Button>
          }
        />
      </Form.Item>

      <Form.Item
        name="code"
        label="验证码"
        rules={[
          { required: true, message: '请输入邮箱验证码' },
          { pattern: /^\d{6}$/, message: '验证码应为 6 位数字' },
        ]}
      >
        <Input
          prefix={<SafetyCertificateOutlined />}
          placeholder="6 位数字验证码"
          maxLength={6}
          inputMode="numeric"
          autoComplete="one-time-code"
        />
      </Form.Item>

      <Button
        block
        type="primary"
        htmlType="submit"
        size="large"
        loading={submitting}
        icon={<LoginOutlined />}
      >
        登录
      </Button>
    </Form>
  );

  const passwordPane = (
    <Form<PasswordFormValues>
      form={passwordForm}
      layout="vertical"
      size="large"
      requiredMark={false}
      onFinish={(values) => {
        void performLogin({
          type: 'password',
          identity: values.identity.trim(),
          credential: values.password,
        });
      }}
    >
      <Form.Item
        name="identity"
        label="身份"
        rules={[{ required: true, message: '请输入邮箱或用户 ID' }]}
      >
        <Input prefix={<MailOutlined />} placeholder="邮箱或用户 ID（handle）" autoComplete="username" />
      </Form.Item>

      <Form.Item
        name="password"
        label="密码"
        rules={[{ required: true, message: '请输入密码' }]}
      >
        <Input.Password
          prefix={<LockOutlined />}
          placeholder="登录密码"
          autoComplete="current-password"
        />
      </Form.Item>

      <Button
        block
        type="primary"
        htmlType="submit"
        size="large"
        loading={submitting}
        icon={<LoginOutlined />}
      >
        登录
      </Button>
    </Form>
  );

  return (
    <div className="login-page">
      <aside className="login-brand">
        <div className="login-brand-content">
          <div className="login-brand-logo">
            <SoundOutlined />
          </div>
          <Typography.Title level={2} className="login-brand-title">
            音乐站管理后台
          </Typography.Title>
          <Typography.Paragraph className="login-brand-subtitle">
            集中管理用户、站点配置、审计日志与后台任务，让站点运营一目了然。
          </Typography.Paragraph>
          <ul className="login-brand-points">
            <li>
              <CheckCircleOutlined /> 用户与上传配额管理
            </li>
            <li>
              <CheckCircleOutlined /> 站点配置与维护任务
            </li>
            <li>
              <CheckCircleOutlined /> 全量操作审计留痕
            </li>
          </ul>
        </div>
        <Typography.Text className="login-brand-footer">个人音乐站 · 管理控制台</Typography.Text>
      </aside>

      <main className="login-panel">
        <Card className="login-card" bordered={false}>
          <div className="login-card-header">
            <Typography.Title level={3} className="login-card-title">
              登录管理后台
            </Typography.Title>
            <Typography.Text type="secondary">仅限管理员账号访问</Typography.Text>
          </div>

          <Tabs
            activeKey={tab}
            onChange={(key) => setTab(key as 'code' | 'password')}
            items={[
              { key: 'code', label: '邮箱验证码', children: codePane },
              { key: 'password', label: '密码登录', children: passwordPane },
            ]}
          />

          <Typography.Paragraph className="login-note" type="secondary">
            验证码 60 秒内不可重复发送；登录状态失效时会自动尝试续期。
          </Typography.Paragraph>
        </Card>
      </main>
    </div>
  );
}
