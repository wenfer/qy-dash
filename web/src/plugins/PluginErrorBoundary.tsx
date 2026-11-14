import React, { Component, ErrorInfo, ReactNode } from 'react';
import { AlertTriangle, RotateCw } from 'lucide-react';

export interface PluginErrorBoundaryProps {
  pluginId: string;
  componentName?: string;
  children?: ReactNode;
  fallback?: ReactNode;
}

interface State {
  hasError: boolean;
  error: Error | null;
}

export class PluginErrorBoundary extends Component<PluginErrorBoundaryProps, State> {
  constructor(props: PluginErrorBoundaryProps) {
    super(props);
    this.state = { hasError: false, error: null };
  }

  static getDerivedStateFromError(error: Error): State {
    return { hasError: true, error };
  }

  componentDidCatch(error: Error, errorInfo: ErrorInfo) {
    console.error(
      `[PluginErrorBoundary] Component exception in plugin "${this.props.pluginId}" (${
        this.props.componentName || 'unknown'
      }):`,
      error,
      errorInfo
    );
  }

  handleRetry = () => {
    this.setState({ hasError: false, error: null });
  };

  render() {
    if (this.state.hasError) {
      if (this.props.fallback) {
        return this.props.fallback;
      }
      return (
        <div className="p-4 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 text-slate-800 dark:text-slate-200 text-xs shadow-xs">
          <div className="flex items-center space-x-2 text-amber-600 dark:text-amber-400 font-semibold">
            <AlertTriangle size={16} />
            <span>插件组件渲染异常: {this.props.pluginId}</span>
          </div>
          {this.props.componentName && (
            <div className="mt-1 text-2xs text-slate-500 dark:text-slate-400">
              组件: <span className="font-mono">{this.props.componentName}</span>
            </div>
          )}
          <p className="mt-2 font-mono text-2xs text-slate-600 dark:text-slate-300 break-all bg-slate-50 dark:bg-slate-950/60 p-2.5 rounded-md border border-slate-200 dark:border-slate-800">
            {this.state.error?.message || '未知运行时异常'}
          </p>
          <button
            onClick={this.handleRetry}
            className="mt-3 px-2.5 py-1 rounded-md bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 flex items-center space-x-1.5 cursor-pointer text-xs font-medium transition"
          >
            <RotateCw size={12} />
            <span>重新加载组件</span>
          </button>
        </div>
      );
    }
    return this.props.children;
  }
}
