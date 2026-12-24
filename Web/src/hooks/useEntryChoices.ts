import { useEffect, useMemo, useState } from 'react';
import { listEntries } from '../api/entries';
import { listLyrics } from '../api/lyrics';
import type { LinkedMVSummary, Lyric, MediaEntry, MediaEntrySummary } from '../api/types';
import { type SearchSelectOption } from '../components/SearchSelect';

export function useEntryChoices(entry: MediaEntry | null, lyricsId: string, linkedId: string, linkedMvs: LinkedMVSummary[]) {
  const [lyricOptions, setLyricOptions] = useState<Lyric[]>([]);
  const [lyricQuery, setLyricQuery] = useState('');
  const [linkOptions, setLinkOptions] = useState<MediaEntrySummary[]>([]);
  const [linkQuery, setLinkQuery] = useState('');
  // 歌词候选（服务端搜索，最多 100 条）
  useEffect(() => {
    let cancelled = false;
    listLyrics({ page: 1, page_size: 100, q: lyricQuery.trim() || undefined })
      .then((page) => {
        if (!cancelled) setLyricOptions(page.items);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [lyricQuery]);

  // 关联候选：歌曲找 MV，MV 找歌曲；限定为条目归属者可见范围
  const linkKind = entry?.kind === 'song' ? 'mv' : 'song';
  useEffect(() => {
    if (!entry) return;
    let cancelled = false;
    listEntries({
      page: 1,
      page_size: 100,
      kind: linkKind,
      owner_id: entry.owner_id,
      q: linkQuery.trim() || undefined,
    })
      .then((page) => {
        if (!cancelled) setLinkOptions(page.items);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [entry, linkKind, linkQuery]);

  const lyricChoices: SearchSelectOption[] = useMemo(() => {
    const options = lyricOptions.map((lyric) => ({
      value: lyric.id,
      label: lyric.name,
      hint: lyric.visibility === 'public' ? '公开' : '仅自己',
    }));
    // 当前挂的歌词不在搜索结果里时保留一项，避免看起来像被清空
    if (lyricsId && !options.some((option) => option.value === lyricsId) && entry?.lyrics) {
      options.unshift({
        value: entry.lyrics.id,
        label: entry.lyrics.name,
        hint: entry.lyrics.visibility === 'public' ? '公开' : '仅自己',
      });
    }
    return options;
  }, [lyricOptions, lyricsId, entry]);

  const linkChoices: SearchSelectOption[] = useMemo(() => {
    const linkedSet = new Set(linkedMvs.map((mv) => mv.id));
    const options = linkOptions
      .filter((item) => (entry?.kind === 'song' ? !linkedSet.has(item.id) : true))
      .map((item) => ({
        value: item.id,
        label: item.title,
        hint: item.artist ?? undefined,
      }));
    if (linkedId && !options.some((option) => option.value === linkedId)) {
      options.unshift({ value: linkedId, label: '当前关联', hint: '不在候选中' });
    }
    return options;
  }, [linkOptions, linkedId, linkedMvs, entry]);

  return { lyricChoices, setLyricQuery, linkChoices, setLinkQuery };
}
