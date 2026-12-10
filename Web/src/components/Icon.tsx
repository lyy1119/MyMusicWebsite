export type IconName =
  | 'library'
  | 'history'
  | 'upload'
  | 'user'
  | 'search'
  | 'play'
  | 'pause'
  | 'prev'
  | 'next'
  | 'close'
  | 'logout'
  | 'chevron-left'
  | 'check'
  | 'playlist'
  | 'plus'
  | 'edit'
  | 'trash'
  | 'up'
  | 'down'
  | 'video'
  | 'repeat'
  | 'repeat-one'
  | 'shuffle'
  | 'single-play'
  | 'lyrics'
  | 'fullscreen'
  | 'fullscreen-exit'
  | 'web-fullscreen'
  | 'web-fullscreen-exit'
  | 'grid'
  | 'rows'
  | 'volume'
  | 'volume-mute'
  | 'share'
  | 'play-list'
  | 'settings'
  | 'download'
  | 'layout-split'
  | 'image';

interface IconProps {
  name: IconName;
  size?: number;
  className?: string;
  /** 实心图标（播放/暂停） */
  filled?: boolean;
}

/** 极简内联 SVG 图标集，避免引入图标库。 */
export function Icon({ name, size = 22, className, filled }: IconProps) {
  const common = {
    width: size,
    height: size,
    viewBox: '0 0 24 24',
    className,
    'aria-hidden': true as const,
    focusable: 'false' as const,
  };
  const stroke = {
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: 1.9,
    strokeLinecap: 'round' as const,
    strokeLinejoin: 'round' as const,
  };

  switch (name) {
    case 'library':
      return (
        <svg {...common} {...stroke}>
          <path d="M9 18V5l12-2v13" />
          <circle cx="6" cy="18" r="3" />
          <circle cx="18" cy="16" r="3" />
        </svg>
      );
    case 'history':
      return (
        <svg {...common} {...stroke}>
          <path d="M1 4v6h6" />
          <path d="M3.5 14a9 9 0 1 0 2.2-9.4L1 10" />
          <path d="M12 7v5l3.5 2" />
        </svg>
      );
    case 'upload':
      return (
        <svg {...common} {...stroke}>
          <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
          <path d="M17 8l-5-5-5 5" />
          <path d="M12 3v13" />
        </svg>
      );
    case 'user':
      return (
        <svg {...common} {...stroke}>
          <path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2" />
          <circle cx="12" cy="7" r="4" />
        </svg>
      );
    case 'search':
      return (
        <svg {...common} {...stroke}>
          <circle cx="11" cy="11" r="8" />
          <path d="M21 21l-4.35-4.35" />
        </svg>
      );
    case 'play':
      return (
        <svg {...common} fill={filled ? 'currentColor' : 'none'} stroke={filled ? 'none' : 'currentColor'} strokeWidth={1.9} strokeLinejoin="round">
          <path d="M7 4.5v15l13-7.5z" />
        </svg>
      );
    case 'pause':
      return (
        <svg {...common} fill="currentColor">
          <rect x="6.5" y="4.5" width="4" height="15" rx="1.4" />
          <rect x="13.5" y="4.5" width="4" height="15" rx="1.4" />
        </svg>
      );
    case 'prev':
      return (
        <svg {...common} fill="currentColor" stroke="currentColor" strokeWidth={1.6} strokeLinejoin="round" strokeLinecap="round">
          <path d="M19 5v14l-10-7z" />
          <path d="M6 5v14" fill="none" />
        </svg>
      );
    case 'next':
      return (
        <svg {...common} fill="currentColor" stroke="currentColor" strokeWidth={1.6} strokeLinejoin="round" strokeLinecap="round">
          <path d="M5 5v14l10-7z" />
          <path d="M18 5v14" fill="none" />
        </svg>
      );
    case 'close':
      return (
        <svg {...common} {...stroke}>
          <path d="M18 6L6 18M6 6l12 12" />
        </svg>
      );
    case 'logout':
      return (
        <svg {...common} {...stroke}>
          <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
          <path d="M16 17l5-5-5-5" />
          <path d="M21 12H9" />
        </svg>
      );
    case 'chevron-left':
      return (
        <svg {...common} {...stroke}>
          <path d="M15 18l-6-6 6-6" />
        </svg>
      );
    case 'check':
      return (
        <svg {...common} {...stroke}>
          <path d="M20 6L9 17l-5-5" />
        </svg>
      );
    case 'playlist':
      return (
        <svg {...common} {...stroke}>
          <path d="M3 6h11M3 12h11M3 18h7" />
          <circle cx="18" cy="16" r="3" />
          <path d="M21 16V8l-3-1" />
        </svg>
      );
    case 'plus':
      return (
        <svg {...common} {...stroke}>
          <path d="M12 5v14M5 12h14" />
        </svg>
      );
    case 'edit':
      return (
        <svg {...common} {...stroke}>
          <path d="M12 20h9" />
          <path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z" />
        </svg>
      );
    case 'trash':
      return (
        <svg {...common} {...stroke}>
          <path d="M3 6h18" />
          <path d="M8 6V4h8v2" />
          <path d="M19 6l-1 14H6L5 6" />
          <path d="M10 11v5M14 11v5" />
        </svg>
      );
    case 'up':
      return (
        <svg {...common} {...stroke}>
          <path d="M12 19V5" />
          <path d="M6 11l6-6 6 6" />
        </svg>
      );
    case 'down':
      return (
        <svg {...common} {...stroke}>
          <path d="M12 5v14" />
          <path d="M6 13l6 6 6-6" />
        </svg>
      );
    case 'download':
      return (
        <svg {...common} {...stroke}>
          <path d="M12 3v12" />
          <path d="M7 11l5 5 5-5" />
          <path d="M4 20h16" />
        </svg>
      );
    case 'settings':
      return (
        <svg {...common} {...stroke}>
          <circle cx="12" cy="12" r="3.2" />
          <path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1 1.55V21a2 2 0 1 1-4 0v-.11a1.7 1.7 0 0 0-1.11-1.55 1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.7 1.7 0 0 0 .34-1.87 1.7 1.7 0 0 0-1.55-1H3a2 2 0 1 1 0-4h.11a1.7 1.7 0 0 0 1.55-1.11 1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.7 1.7 0 0 0 1.87.34H9a1.7 1.7 0 0 0 1-1.55V3a2 2 0 1 1 4 0v.11a1.7 1.7 0 0 0 1 1.55 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87V9a1.7 1.7 0 0 0 1.55 1H21a2 2 0 1 1 0 4h-.11a1.7 1.7 0 0 0-1.55 1z" />
        </svg>
      );
    case 'play-list':
      return (
        <svg {...common} {...stroke}>
          <path d="M4 6h11" />
          <path d="M4 12h11" />
          <path d="M4 18h7" />
          <path d="M18 10v8" />
          <path d="M21 14l-3 4-3-4" fill="none" />
        </svg>
      );
    case 'layout-split':
      return (
        <svg {...common} {...stroke}>
          <rect x="3" y="4" width="18" height="16" rx="2.5" />
          <path d="M12 4v16" />
        </svg>
      );
    case 'image':
      return (
        <svg {...common} {...stroke}>
          <rect x="3" y="4" width="18" height="16" rx="2.5" />
          <circle cx="9" cy="10" r="1.6" />
          <path d="M4.5 18l4.8-5 3.2 3.2 2.5-2.4L19.5 18" />
        </svg>
      );
    case 'share':
      return (
        <svg {...common} {...stroke}>
          <circle cx="18" cy="5" r="3" />
          <circle cx="6" cy="12" r="3" />
          <circle cx="18" cy="19" r="3" />
          <path d="M8.6 13.5l6.8 3.9" />
          <path d="M15.4 6.6L8.6 10.5" />
        </svg>
      );
    case 'volume':
      return (
        <svg {...common} {...stroke}>
          <path d="M11 5L6 9H3v6h3l5 4z" />
          <path d="M15.5 8.5a5 5 0 0 1 0 7" />
          <path d="M18.5 5.5a9 9 0 0 1 0 13" />
        </svg>
      );
    case 'volume-mute':
      return (
        <svg {...common} {...stroke}>
          <path d="M11 5L6 9H3v6h3l5 4z" />
          <path d="M16 9l5 6" />
          <path d="M21 9l-5 6" />
        </svg>
      );
    case 'grid':
      return (
        <svg {...common} {...stroke}>
          <rect x="3" y="3" width="7" height="7" rx="1.5" />
          <rect x="14" y="3" width="7" height="7" rx="1.5" />
          <rect x="3" y="14" width="7" height="7" rx="1.5" />
          <rect x="14" y="14" width="7" height="7" rx="1.5" />
        </svg>
      );
    case 'rows':
      return (
        <svg {...common} {...stroke}>
          <rect x="3" y="4" width="18" height="4.5" rx="1.5" />
          <rect x="3" y="12" width="18" height="4.5" rx="1.5" />
          <rect x="3" y="20" width="18" height="1" rx="0.5" />
        </svg>
      );
    case 'fullscreen':
      return (
        <svg {...common} {...stroke}>
          <path d="M8 3H5a2 2 0 0 0-2 2v3" />
          <path d="M16 3h3a2 2 0 0 1 2 2v3" />
          <path d="M21 16v3a2 2 0 0 1-2 2h-3" />
          <path d="M3 16v3a2 2 0 0 0 2 2h3" />
        </svg>
      );
    case 'fullscreen-exit':
      return (
        <svg {...common} {...stroke}>
          <path d="M8 3v3a2 2 0 0 1-2 2H3" />
          <path d="M16 3v3a2 2 0 0 0 2 2h3" />
          <path d="M21 16h-3a2 2 0 0 0-2 2v3" />
          <path d="M3 16h3a2 2 0 0 1 2 2v3" />
        </svg>
      );
    case 'web-fullscreen':
      return (
        <svg {...common} {...stroke}>
          <rect x="3" y="4" width="18" height="16" rx="2.5" />
          <path d="M9 9h6v6H9z" fill="currentColor" stroke="none" />
        </svg>
      );
    case 'web-fullscreen-exit':
      return (
        <svg {...common} {...stroke}>
          <rect x="3" y="4" width="18" height="16" rx="2.5" />
          <path d="M11 14H8v-3" />
          <path d="M13 10h3v3" />
        </svg>
      );
    case 'repeat':
      return (
        <svg {...common} {...stroke}>
          <path d="M17 2l4 4-4 4" />
          <path d="M3 11V9a4 4 0 0 1 4-4h14" />
          <path d="M7 22l-4-4 4-4" />
          <path d="M21 13v2a4 4 0 0 1-4 4H3" />
        </svg>
      );
    case 'repeat-one':
      return (
        <svg {...common} {...stroke}>
          <path d="M17 2l4 4-4 4" />
          <path d="M3 11V9a4 4 0 0 1 4-4h14" />
          <path d="M7 22l-4-4 4-4" />
          <path d="M21 13v2a4 4 0 0 1-4 4H3" />
          <text x="12" y="15.5" textAnchor="middle" fontSize="8" fill="currentColor" stroke="none">
            1
          </text>
        </svg>
      );
    case 'shuffle':
      return (
        <svg {...common} {...stroke}>
          <path d="M16 3h5v5" />
          <path d="M4 20L21 3" />
          <path d="M21 16v5h-5" />
          <path d="M15 15l6 6" />
          <path d="M4 4l5 5" />
        </svg>
      );
    case 'single-play':
      return (
        <svg {...common} {...stroke}>
          <path d="M8 5v14l11-7z" fill="currentColor" stroke="none" />
          <path d="M19 4v16" />
        </svg>
      );
    case 'video':
      return (
        <svg {...common} {...stroke}>
          <rect x="2.5" y="6" width="13" height="12" rx="3" />
          <path d="M15.5 11l6-3.5v9L15.5 13z" />
        </svg>
      );
    case 'lyrics':
      return (
        <svg {...common} {...stroke}>
          <path d="M5 3.5h9l5 5v12H5z" />
          <path d="M14 3.5v5h5" />
          <path d="M8.5 12.5h7M8.5 16.5h5" />
        </svg>
      );
    default:
      return null;
  }
}
