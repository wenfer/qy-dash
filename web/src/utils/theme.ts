import { ThemePack } from '../types';

export type Theme = 'light' | 'dark';

export const THEME_STORAGE_KEY = 'qy_theme';
export const THEME_PACK_STORAGE_KEY = 'qy_theme_pack';

export const BUILTIN_THEME_PACKS: ThemePack[] = [
  {
    id: 'apple-glass',
    name: 'Liquid Glass (默认)',
    author: 'QY-DASH',
    version: '1.0.0',
    description: '通透毛玻璃与苹果系统色板',
    light: {
      '--accent': '#0a84ff',
      '--ok': '#13854a',
      '--warn': '#b85900',
      '--bad': '#e5342b',
    },
    dark: {
      '--accent': '#409cff',
      '--ok': '#30d158',
      '--warn': '#ff9f0a',
      '--bad': '#ff453a',
    },
  },
  {
    id: 'komari-minimal',
    name: 'Komari Minimal',
    author: 'Community',
    version: '1.0.0',
    description: '极简高对比石板灰，专注指标数据阅读',
    light: {
      '--accent': '#2563eb',
      '--ok': '#16a34a',
      '--warn': '#d97706',
      '--bad': '#dc2626',
      '--glass-1': 'rgba(255, 255, 255, 0.85)',
      '--glass-2': 'rgba(255, 255, 255, 0.72)',
    },
    dark: {
      '--accent': '#60a5fa',
      '--ok': '#4ade80',
      '--warn': '#fbbf24',
      '--bad': '#f87171',
      '--glass-1': 'rgba(15, 23, 42, 0.82)',
      '--glass-2': 'rgba(15, 23, 42, 0.7)',
    },
  },
  {
    id: 'cyber-emerald',
    name: 'Emerald Matrix',
    author: 'Community',
    version: '1.0.0',
    description: '深邃翡翠矩阵配色',
    light: {
      '--accent': '#059669',
      '--ok': '#10b981',
      '--warn': '#d97706',
      '--bad': '#e11d48',
    },
    dark: {
      '--accent': '#34d399',
      '--ok': '#10b981',
      '--warn': '#fbbf24',
      '--bad': '#fb7185',
      '--glass-1': 'rgba(6, 24, 20, 0.65)',
      '--glass-2': 'rgba(6, 24, 20, 0.5)',
    },
  },
  {
    id: 'sunset-amber',
    name: 'Sunset Amber',
    author: 'Community',
    version: '1.0.0',
    description: '暖阳琥珀与玫瑰点缀',
    light: {
      '--accent': '#ea580c',
      '--ok': '#15803d',
      '--warn': '#ca8a04',
      '--bad': '#dc2626',
    },
    dark: {
      '--accent': '#fb923c',
      '--ok': '#4ade80',
      '--warn': '#facc15',
      '--bad': '#f87171',
      '--glass-1': 'rgba(32, 20, 16, 0.62)',
      '--glass-2': 'rgba(32, 20, 16, 0.48)',
    },
  },
];

const MANAGED_CSS_VARS = [
  '--accent',
  '--ok',
  '--warn',
  '--bad',
  '--glass-1',
  '--glass-1-hover',
  '--glass-2',
  '--glass-3',
  '--glass-modal',
  '--glass-outer',
  '--glass-hi',
];

export const getStoredTheme = (): Theme => {
  if (typeof window === 'undefined') return 'light';
  const saved = localStorage.getItem(THEME_STORAGE_KEY);
  if (saved === 'dark' || saved === 'light') {
    return saved;
  }
  return 'light';
};

export const getStoredThemePackId = (): string => {
  if (typeof window === 'undefined') return 'apple-glass';
  return localStorage.getItem(THEME_PACK_STORAGE_KEY) || 'apple-glass';
};

export const applyThemeToDocument = (theme: Theme, pack?: ThemePack | null) => {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  if (theme === 'dark') {
    root.classList.add('dark');
  } else {
    root.classList.remove('dark');
  }
  localStorage.setItem(THEME_STORAGE_KEY, theme);

  // Clear previously injected pack overrides so switching back restores defaults cleanly
  for (const v of MANAGED_CSS_VARS) {
    root.style.removeProperty(v);
  }

  const activePack = pack || BUILTIN_THEME_PACKS.find((p) => p.id === getStoredThemePackId());
  if (activePack) {
    localStorage.setItem(THEME_PACK_STORAGE_KEY, activePack.id);
    const vars = theme === 'dark' ? activePack.dark : activePack.light;
    if (vars) {
      for (const [k, v] of Object.entries(vars)) {
        if (k.startsWith('--') && typeof v === 'string') {
          root.style.setProperty(k, v);
        }
      }
    }
    const styleId = 'qy-theme-pack-css';
    let styleEl = document.getElementById(styleId) as HTMLStyleElement | null;
    if (activePack.custom_css) {
      if (!styleEl) {
        styleEl = document.createElement('style');
        styleEl.id = styleId;
        document.head.appendChild(styleEl);
      }
      styleEl.textContent = activePack.custom_css;
    } else if (styleEl) {
      styleEl.remove();
    }
  }
};
