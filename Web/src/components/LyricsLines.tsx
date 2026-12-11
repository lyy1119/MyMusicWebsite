import type { LyricBlock } from '../utils/lrc';

interface LyricsLinesProps {
  blocks: LyricBlock[];
  activeIndex: number;
  onSeek: (seconds: number) => void;
  /** 供父组件收集每块 DOM，用于自动滚动到当前高亮行 */
  onBlockRef?: (index: number, element: HTMLParagraphElement | null) => void;
}

/**
 * 歌词列表：一个「歌词块」= 一个 <p>，块内同一时间戳的多行各自一个 <span>。
 *
 * 拆成独立组件是为了能对渲染结构写单元测试
 * （双语/合唱时同时间戳的多行必须落在同一个 <p> 里，整块一起高亮）。
 */
export function LyricsLines({ blocks, activeIndex, onSeek, onBlockRef }: LyricsLinesProps) {
  return (
    <>
      {blocks.map((block, blockIndex) => (
        <p
          key={`${block.time}-${blockIndex}`}
          ref={(element) => {
            onBlockRef?.(blockIndex, element);
          }}
          className={`lyrics__line${blockIndex === activeIndex ? ' is-active' : ''}`}
          onClick={() => onSeek(block.time)}
        >
          {block.texts.map((text, lineIndex) => (
            <span key={`${block.time}-${lineIndex}`} className="lyrics__line-text">
              {text}
            </span>
          ))}
        </p>
      ))}
    </>
  );
}
