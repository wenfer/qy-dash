import React from 'react';

export interface BadgeProps extends React.HTMLAttributes<HTMLSpanElement> {
  variant?: 'default' | 'success' | 'warning' | 'danger' | 'info';
  size?: 'sm' | 'md';
  dot?: boolean;
}

export const Badge: React.FC<BadgeProps> = ({
  children,
  variant = 'default',
  size = 'md',
  dot = false,
  className = '',
  ...rest
}) => {
  const baseClasses = 'inline-flex items-center font-medium rounded-sm';

  const sizeClasses = {
    sm: 'px-1.5 py-0.5 text-2xs space-x-1',
    md: 'px-2 py-0.5 text-xs space-x-1.5',
  }[size];

  const variantClasses = {
    default: 'bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700/80',
    success: 'bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700/80',
    warning: 'bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700/80',
    danger: 'bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700/80',
    info: 'bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700/80',
  }[variant];

  const dotClasses = {
    default: 'bg-slate-400',
    success: 'bg-ok',
    warning: 'bg-warn',
    danger: 'bg-bad',
    info: 'bg-accent',
  }[variant];

  return (
    <span className={`${baseClasses} ${sizeClasses} ${variantClasses} ${className}`} {...rest}>
      {dot && <span className={`w-1.5 h-1.5 rounded-full ${dotClasses} shrink-0`} />}
      <span>{children}</span>
    </span>
  );
};
