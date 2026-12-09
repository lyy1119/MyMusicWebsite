/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** 可选：API 基础路径，默认 /api。 */
  readonly VITE_API_BASE?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
