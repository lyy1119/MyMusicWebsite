import { describe, expect, it } from 'vitest';
import { findActiveBlock, parseLrc } from './lrc';

describe('parseLrc 基础解析', () => {
  it('解析普通行并按时间排序', () => {
    const { blocks } = parseLrc('[00:03.00]第二句\n[00:01.50]第一句');
    expect(blocks).toHaveLength(2);
    expect(blocks[0].time).toBeCloseTo(1.5);
    expect(blocks[0].texts).toEqual(['第一句']);
    expect(blocks[1].time).toBeCloseTo(3);
  });

  it('支持 mm:ss、mm:ss.x、mm:ss.xxx 与冒号毫秒写法', () => {
    const { blocks } = parseLrc(
      ['[00:01]甲', '[00:02.5]乙', '[00:03.250]丙', '[00:04:75]丁'].join('\n'),
    );
    expect(blocks.map((b) => b.time)).toEqual([1, 2.5, 3.25, 4.75]);
  });

  it('一行多个时间戳会生成多块', () => {
    const { blocks } = parseLrc('[00:10.00][00:20.00]副歌');
    expect(blocks).toHaveLength(2);
    expect(blocks.every((b) => b.texts[0] === '副歌')).toBe(true);
  });

  it('只有时间戳没有文字的行被跳过', () => {
    const { blocks } = parseLrc('[00:10.00]\n[00:12.00]有词');
    expect(blocks).toHaveLength(1);
    expect(blocks[0].texts).toEqual(['有词']);
  });

  it('offset 元数据会整体平移时间轴', () => {
    const { blocks } = parseLrc('[offset:-500]\n[00:10.00]词');
    expect(blocks[0].time).toBeCloseTo(9.5);
  });
});

describe('parseLrc 同一时间戳分组（方案 C）', () => {
  it('同时间戳的两行合并成一个块', () => {
    const { blocks } = parseLrc('[00:15.20]日文原文\n[00:15.20]中文翻译');
    expect(blocks).toHaveLength(1);
    expect(blocks[0].time).toBeCloseTo(15.2);
    expect(blocks[0].texts).toEqual(['日文原文', '中文翻译']);
  });

  it('三行同时间戳（原文/译文/罗马音）合并成一个块', () => {
    const { blocks } = parseLrc(
      ['[00:15.20]原文', '[00:15.20]译文', '[00:15.20]Roman'].join('\n'),
    );
    expect(blocks).toHaveLength(1);
    expect(blocks[0].texts).toHaveLength(3);
  });

  it('时间戳只差一点点也不会被合并（不设容差）', () => {
    const { blocks } = parseLrc('[00:15.20]甲\n[00:15.21]乙');
    expect(blocks).toHaveLength(2);
  });

  it('同时间戳且内容完全相同的行会去重', () => {
    const { blocks } = parseLrc('[00:15.20]同一句\n[00:15.20]同一句');
    expect(blocks).toHaveLength(1);
    expect(blocks[0].texts).toEqual(['同一句']);
  });

  it('分组后不同时间的块顺序正确', () => {
    const { blocks } = parseLrc(
      ['[00:05.00]A', '[00:05.00]A2', '[00:09.00]B', '[00:09.00]B2'].join('\n'),
    );
    expect(blocks.map((b) => b.texts)).toEqual([['A', 'A2'], ['B', 'B2']]);
  });
});

describe('findActiveBlock', () => {
  const { blocks } = parseLrc('[00:00.00]一\n[00:05.00]二\n[00:05.00]二译\n[00:10.00]三');

  it('早于第一块返回 -1', () => {
    expect(findActiveBlock(blocks, -1)).toBe(-1);
  });

  it('命中对应块', () => {
    expect(findActiveBlock(blocks, 0)).toBe(0);
    expect(findActiveBlock(blocks, 5)).toBe(1);
    expect(findActiveBlock(blocks, 9.9)).toBe(1);
    expect(findActiveBlock(blocks, 10)).toBe(2);
  });

  it('空歌词返回 -1', () => {
    expect(findActiveBlock([], 5)).toBe(-1);
  });
});

describe('短歌词（50-200ms）', () => {
  it('50ms 间隔的三句都能被命中（不会跳过）', () => {
    const { blocks } = parseLrc('[00:10.00]A\n[00:10.05]B\n[00:10.10]C');
    expect(blocks).toHaveLength(3);
    // 提前量 50ms：A 从 9.95 起，B 从 10.00 起，C 从 10.05 起
    expect(findActiveBlock(blocks, 9.96)).toBe(0);
    expect(findActiveBlock(blocks, 10.01)).toBe(1);
    expect(findActiveBlock(blocks, 10.06)).toBe(2);
  });

  it('相邻短句各自的可显示窗口不被提前量压缩', () => {
    const { blocks } = parseLrc('[00:10.00]A\n[00:10.05]B\n[00:10.15]C');
    // A: [9.95, 10.00)，B: [10.00, 10.10)，C: [10.10, ...)
    const inWindow = (t: number, index: number) => findActiveBlock(blocks, t) === index;
    expect(inWindow(9.95, 0)).toBe(true);
    expect(inWindow(9.99, 0)).toBe(true);
    expect(inWindow(10.0, 1)).toBe(true);
    expect(inWindow(10.09, 1)).toBe(true);
    expect(inWindow(10.1, 2)).toBe(true);
  });
});
