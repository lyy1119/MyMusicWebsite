type IconName =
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
  | 'check';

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
    default:
      return null;
  }
}
