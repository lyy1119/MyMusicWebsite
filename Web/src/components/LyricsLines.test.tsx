import { describe, expect, it, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { LyricsLines } from './LyricsLines';
import { findActiveBlock, parseLrc } from '../utils/lrc';

/** 解析 LRC 后直接渲染成 HTML 字符串，断言结构与高亮 class。 */
function render(raw: string, currentSeconds = -1) {
  const { blocks } = parseLrc(raw);
  const activeIndex = findActiveBlock(blocks, currentSeconds);
  return renderToStaticMarkup(
    <LyricsLines blocks={blocks} activeIndex={activeIndex} onSeek={() => undefined} />,
  );
}

describe('LyricsLines 渲染结构', () => {
  it('每个歌词块渲染为一个 <p class="lyrics__line">', () => {
    const html = render('[00:00.00]第一句\n[00:05.00]第二句');
    expect((html.match(/<p class="lyrics__line/g) ?? []).length).toBe(2);
    expect(html).toContain('<span class="lyrics__line-text">第一句</span>');
    expect(html).toContain('<span class="lyrics__line-text">第二句</span>');
  });

  it('同一时间戳的两行落在同一个 <p> 里，各自一个 <span>', () => {
    const html = render('[00:15.20]日文原文\n[00:15.20]中文翻译');
    // 只有一个段落
    expect((html.match(/<p class="lyrics__line/g) ?? []).length).toBe(1);
    // 段落里有两个 span，顺序与文件一致
    const spanMatches = html.match(/<span class="lyrics__line-text">([^<]*)<\/span>/g) ?? [];
    expect(spanMatches).toHaveLength(2);
    expect(spanMatches[0]).toContain('日文原文');
    expect(spanMatches[1]).toContain('中文翻译');
  });

  it('当前块加 is-active，且双语两行同属一个高亮块', () => {
    const html = render('[00:00.00]上一句\n[00:15.20]原文\n[00:15.20]译文\n[00:30.00]下一句', 16);
    // 恰好一个 is-active
    expect((html.match(/is-active/g) ?? []).length).toBe(1);
    // is-active 出现在包含这两行的那个 <p> 上
    const activeParagraph = html.match(/<p class="lyrics__line is-active">([\s\S]*?)<\/p>/);
    expect(activeParagraph).not.toBeNull();
    expect(activeParagraph?.[1]).toContain('原文');
    expect(activeParagraph?.[1]).toContain('译文');
  });

  it('还没到第一句时没有高亮', () => {
    const html = render('[00:10.00]第一句', -1);
    expect(html).not.toContain('is-active');
  });

  it('文本中的特殊字符被正确转义', () => {
    const html = render('[00:00.00]a < b & c');
    expect(html).toContain('a &lt; b &amp; c');
    expect(html).not.toContain('<b');
  });

  it('点击回调拿到的是块时间（秒）', async () => {
    const onSeek = vi.fn();
    const { blocks } = parseLrc('[00:12.50]某句\n[00:12.50]译文');
    // 直接验证组件把 block.time 传给 onSeek：用 react 的 createElement + 手动调用 props
    const element = LyricsLines({ blocks, activeIndex: 0, onSeek });
    const paragraph = (element as unknown as { props: { children: { props: Record<string, unknown> }[] } })
      .props.children[0];
    (paragraph.props.onClick as () => void)();
    expect(onSeek).toHaveBeenCalledWith(12.5);
  });
});
