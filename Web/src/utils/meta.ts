import { useEffect } from 'react';

export interface PageMeta {
  title?: string;
  description?: string;
  /** 绝对或相对地址；相对地址会补成绝对 URL 供社交卡片使用 */
  image?: string;
  /** og:type，默认 website */
  type?: string;
}

/** 把相对路径补成绝对 URL（OG/JSON-LD 需要绝对地址）。 */
function absolute(url: string): string {
  try {
    return new URL(url, window.location.origin).href;
  } catch {
    return url;
  }
}

function setMetaTag(attr: 'name' | 'property', key: string, content?: string): void {
  if (content === undefined) return;
  let el = document.head.querySelector<HTMLMetaElement>(`meta[${attr}="${key}"]`);
  if (!el) {
    el = document.createElement('meta');
    el.setAttribute(attr, key);
    document.head.appendChild(el);
  }
  el.setAttribute('content', content);
}

function setLinkTag(rel: string, href?: string): void {
  if (!href) return;
  let el = document.head.querySelector<HTMLLinkElement>(`link[rel="${rel}"]`);
  if (!el) {
    el = document.createElement('link');
    el.setAttribute('rel', rel);
    document.head.appendChild(el);
  }
  el.setAttribute('href', href);
}

/**
 * 站内跳转时同步页面元数据（标题、描述、社交卡片）。
 *
 * 首屏由服务端按路由注入（见 internal/api/seo.go），这里负责客户端路由切换：
 * 让浏览器标签页标题、分享预览与爬虫读到的信息随页面变化。
 */
export function usePageMeta(meta: PageMeta): void {
  const { title, description, image, type } = meta;

  useEffect(() => {
    if (title) document.title = title;
    setMetaTag('property', 'og:title', title);
    setMetaTag('property', 'og:type', type ?? (title ? 'website' : undefined));
    setMetaTag('name', 'description', description);
    setMetaTag('property', 'og:description', description);
    setMetaTag('name', 'twitter:description', description);
    setMetaTag('name', 'twitter:title', title);
    if (image) {
      const url = absolute(image);
      setMetaTag('property', 'og:image', url);
      setMetaTag('name', 'twitter:image', url);
      setLinkTag('image_src', url);
    }
    setMetaTag('property', 'og:url', window.location.href);
    setLinkTag('canonical', window.location.href);
  }, [title, description, image, type]);
}
