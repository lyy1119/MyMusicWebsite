import { Component, type ErrorInfo, type ReactNode } from 'react';

interface Props {
  children: ReactNode;
}

interface State {
  error: Error | null;
}

/**
 * 兜底错误边界：任何渲染期异常都显示可点的恢复界面，
 * 而不是留一个白屏。部署后旧 chunk 失效也会走到这里。
 */
export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: Error): State {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo): void {
    // 控制台留一份完整堆栈，方便排查
    console.error('页面渲染出错：', error, info.componentStack);
  }

  private reload = () => {
    window.location.reload();
  };

  private goHome = () => {
    window.location.assign('/');
  };

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;

    const staleChunk = /dynamically imported module|Importing a module script failed|Failed to fetch/i.test(
      error.message,
    );

    return (
      <div className="page page--immersive boot-error">
        <h1 className="boot-error__title">{staleChunk ? '页面已更新' : '页面出错了'}</h1>
        <p className="boot-error__text">
          {staleChunk
            ? '站点刚刚发布了新版本，当前页面引用的资源已失效。重新加载即可。'
            : error.message || '发生了未知错误。'}
        </p>
        <div className="boot-error__actions">
          <button type="button" className="btn btn--primary" onClick={this.reload}>
            重新加载
          </button>
          <button type="button" className="btn btn--ghost" onClick={this.goHome}>
            回到媒体库
          </button>
        </div>
      </div>
    );
  }
}
