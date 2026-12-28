/** 上传配额：-1 表示无限制；0 表示只能收听；已用尽（used >= limit）时也不能再上传。 */
export function canUploadWithinQuota(limitBytes: number, usedBytes: number): boolean {
  if (limitBytes < 0) return true;
  return usedBytes < limitBytes;
}
