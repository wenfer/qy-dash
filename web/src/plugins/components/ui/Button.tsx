import React from 'react';
import { Loader2 } from 'lucide-react';

export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: 'primary' | 'secondary' | 'danger' | 'ghost' | 'outline';
  size?: 'sm' | 'md' | 'lg';
  isLoading?: boolean;
  icon?: React.ReactNode;
}

export const Button: React.FC<ButtonProps> = ({
  children,
  variant = 'secondary',
  size = 'md',
  isLoading = false,
  icon,
  className = '',
  disabled,
  ...rest
}) => {
  const baseClasses =
    'inline-flex items-center justify-center font-medium rounded-md transition cursor-pointer select-none disabled:opacity-50 disabled:cursor-not-allowed';

  const sizeClasses = {
    sm: 'px-2 py-1 text-2xs space-x-1',
    md: 'px-3 py-1.5 text-xs space-x-1.5',
    lg: 'px-4 py-2 text-sm space-x-2',
  }[size];

  const variantClasses = {
    primary: 'bg-accent hover:bg-accent/85 text-white shadow-xs',
    secondary:
      'glass-btn text-slate-700 dark:text-slate-200 shadow-xs',
    danger:
      'bg-bad hover:bg-bad/85 text-white shadow-xs',
    ghost:
      'bg-transparent hover:bg-white/50 dark:hover:bg-white/10 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white',
    outline:
      'bg-transparent border border-slate-300 dark:border-slate-700 hover:bg-white/40 dark:hover:bg-white/[0.06] text-slate-700 dark:text-slate-300',
  }[variant];

  return (
    <button
      className={`${baseClasses} ${sizeClasses} ${variantClasses} ${className}`}
      disabled={disabled || isLoading}
      {...rest}
    >
      {isLoading ? (
        <Loader2 className="animate-spin -ml-0.5 mr-1.5 h-3.5 w-3.5 text-current shrink-0" />
      ) : (
        icon && <span className="shrink-0">{icon}</span>
      )}
      <span>{children}</span>
    </button>
  );
};
