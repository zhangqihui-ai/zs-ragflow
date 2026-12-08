import { useLayoutEffect, useState } from 'react';

type Theme = 'light' | 'dark';
type ThemePreference = 'system' | Theme;
const storageKey = 'zs-rag.theme';
const darkModeQuery = '(prefers-color-scheme: dark)';

export function useTheme() {
  const [preference, setPreference] = useState<ThemePreference>(() => {
    try {
      const saved = localStorage.getItem(storageKey);
      if (saved === 'light' || saved === 'dark') return saved;
    } catch {
      // Theme still works for the current page when storage is unavailable.
    }
    return 'system';
  });

  const [systemDark, setSystemDark] = useState(() => window.matchMedia(darkModeQuery).matches);
  const theme = preference === 'system' ? (systemDark ? 'dark' : 'light') : preference;

  useLayoutEffect(() => {
    if (preference !== 'system') return;
    const system = window.matchMedia(darkModeQuery);
    const update = () => setSystemDark(system.matches);
    system.addEventListener('change', update);
    update();
    return () => system.removeEventListener('change', update);
  }, [preference]);

  useLayoutEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  function changeTheme(value: Theme) {
    setPreference(value);
    try {
      localStorage.setItem(storageKey, value);
    } catch {
      // Theme still works for the current page when storage is unavailable.
    }
  }

  return { theme, changeTheme };
}
