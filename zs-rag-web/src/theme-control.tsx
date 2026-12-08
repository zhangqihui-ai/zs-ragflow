import { Moon, Sun } from 'lucide-react';
import { useTheme } from './theme';

export function ThemeControl() {
  const { theme, changeTheme } = useTheme();
  const dark = theme === 'dark';
  const label = dark ? '切换到浅色主题' : '切换到深色主题';
  const Icon = dark ? Moon : Sun;
  return (
    <button type="button" className="icon-button" aria-label={label} title={label}
      onClick={() => changeTheme(dark ? 'light' : 'dark')}>
      <Icon size={17} aria-hidden="true" />
    </button>
  );
}
