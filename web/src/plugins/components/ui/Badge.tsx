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
    default: 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300 border border-slate-200 dark:border-slate-700',
    success: 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700',
    warning: 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700',
    danger: 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700',
    info: 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700',
  }[variant];

  const dotClasses = {
    default: 'bg-slate-400',
    success: 'bg-emerald-500',
    /* deslop-ignore-next-line 05 */
    warning: 'bg-amber-500',
    danger: 'bg-rose-500',
    info: 'bg-sky-500',
  }[variant];

  return (
    <span className={`${baseClasses} ${sizeClasses} ${variantClasses} ${className}`} {...rest}>
      {dot && <span className={`w-1.5 h-1.5 rounded-full ${dotClasses} shrink-0`} />}
      <span>{children}</span>
    </span>
  );
};
