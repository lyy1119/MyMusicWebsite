import { useCallback, useEffect, useState } from 'react';
import {
  enterVideoFullscreen,
  exitVideoFullscreen,
  isVideoFullscreen,
  canUseVideoFullscreen,
} from '../player';

/** 歌曲播放页的三种布局 */
const PLAY_LAYOUT_KEY = 'pmusic_play_layout';
type PlayLayout = 'split' | 'lyrics' | 'cover';

export function usePlayLayout() {
  // 全屏（视频自身）/ 网页全屏（页面内铺满）
  const [webFullscreen, setWebFullscreen] = useState(false);
  // 歌曲页布局：分栏（默认）/ 仅歌词 / 仅封面
  const [layout, setLayout] = useState<PlayLayout>(() => {
    try {
      const saved = localStorage.getItem(PLAY_LAYOUT_KEY);
      return saved === 'lyrics' || saved === 'cover' ? saved : 'split';
    } catch {
      return 'split';
    }
  });
  const [videoFullscreen, setVideoFullscreen] = useState(false);

  // 网页全屏：给 body 加类，锁滚动并提升视频覆盖层层级
  useEffect(() => {
    document.body.classList.toggle('player-fullscreen', webFullscreen);
    return () => document.body.classList.remove('player-fullscreen');
  }, [webFullscreen]);

  // 视频自身全屏：跟随浏览器 fullscreenchange（用户按 Esc 也会同步）
  useEffect(() => {
    const onChange = () => setVideoFullscreen(isVideoFullscreen());
    document.addEventListener('fullscreenchange', onChange);
    onChange();
    return () => document.removeEventListener('fullscreenchange', onChange);
  }, []);

  // 网页全屏下按 Esc 退出
  useEffect(() => {
    if (!webFullscreen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setWebFullscreen(false);
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [webFullscreen]);

  useEffect(() => {
    try {
      localStorage.setItem(PLAY_LAYOUT_KEY, layout);
    } catch {
      // 隐私模式忽略
    }
  }, [layout]);

  const toggleVideoFullscreen = useCallback(async () => {
    try {
      if (isVideoFullscreen()) {
        await exitVideoFullscreen();
        return;
      }
      if (!canUseVideoFullscreen()) {
        // iOS 等不支持对 <video> 全屏时，退化成网页全屏
        setWebFullscreen(true);
        return;
      }
      if (webFullscreen) setWebFullscreen(false);
      await enterVideoFullscreen();
    } catch {
      setWebFullscreen(true);
    }
  }, [webFullscreen]);

  return { webFullscreen, setWebFullscreen, layout, setLayout, videoFullscreen, toggleVideoFullscreen };
}
