// 每个列表独立持有一个实例。区分“新请求覆盖旧请求”和“追加期间拒绝重复点击”。
export class ListRequests {
  private version = 0;
  private busy = false;

  invalidate() {
    this.version++;
    this.busy = false;
  }

  async run<T>(
    read: () => Promise<T>,
    handlers: { success(data: T): void; failure(error: unknown): void; finish(): void },
    mode: 'replace' | 'append' = 'replace',
  ) {
    if (this.busy && mode === 'append') return;
    const request = ++this.version;
    this.busy = true;
    try {
      const result = await read();
      if (this.version === request) handlers.success(result);
    } catch (err) {
      if (this.version === request) handlers.failure(err);
    } finally {
      if (this.version === request) {
        this.busy = false;
        handlers.finish();
      }
    }
  }
}
