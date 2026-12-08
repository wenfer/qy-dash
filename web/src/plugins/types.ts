import React from 'react';

export interface PluginManifestTab {
  id: string;
  title: string;
  icon?: string;
  component?: string;
}

export interface PluginManifestDrawerAction {
  id: string;
  title: string;
  icon?: string;
  component?: string;
}

export interface PluginManifestWidget {
  id: string;
  title: string;
  span?: number;
  component?: string;
  target?: string;
}

export interface PluginManifest {
  id: string;
  name: string;
  version: string;
  description?: string;
  author?: string;
  homepage?: string;
  repository?: string;
  license?: string;
  min_host_version?: string;
  main?: string;
  entrypoint?: {
    binary?: string;
    args?: string[];
    env?: Record<string, string>;
  };
  ui?: {
    entrypoint?: string;
    tabs?: PluginManifestTab[];
    widgets?: PluginManifestWidget[];
  };
  frontend?: {
    esm?: string;
    extension_points?: {
      navigation_tabs?: PluginManifestTab[];
      drawer_actions?: PluginManifestDrawerAction[];
      overview_widgets?: PluginManifestWidget[];
    };
  };
  permissions?: string[];
  capabilities?: string[];
}

export interface PluginProcessMetrics {
  running: boolean;
  pid: number;
  uptime_seconds: number;
  cpu_percent: number;
  memory_rss_bytes: number;
}

export interface PluginItem {
  id: string;
  name: string;
  version: string;
  description: string;
  author?: string;
  status: 'INSTALLED' | 'ENABLED' | 'DISABLED' | 'CRASHED' | 'FAILED' | string;
  install_type?: string;
  install_source?: string;
  ui_bundle_path?: string;
  manifest?: PluginManifest | null;
  process?: PluginProcessMetrics;
  created_at?: string;
  updated_at?: string;
}

export interface DrawerActionContext {
  server: any;
  stats?: any;
  node?: any;
  item?: any;
  onCloseDrawer: () => void;
  refreshHostData?: () => void;
  api: {
    get: <T = any>(url: string) => Promise<T>;
    post: <T = any>(url: string, body?: any) => Promise<T>;
    delete: <T = any>(url: string) => Promise<T>;
  };
}

export interface OverviewWidgetContext {
  overview?: any;
  servers?: any[];
  api: {
    get: <T = any>(url: string) => Promise<T>;
    post: <T = any>(url: string, body?: any) => Promise<T>;
    delete: <T = any>(url: string) => Promise<T>;
  };
}

export interface PluginTabDefinition {
  id: string;
  pluginId: string;
  title: string;
  icon?: string | React.ComponentType<{ className?: string; size?: number }>;
  component: React.ComponentType<any>;
  order?: number;
}

export interface PluginDrawerActionDefinition {
  id: string;
  pluginId: string;
  title: string;
  icon?: string | React.ComponentType<{ className?: string; size?: number }>;
  component?: React.ComponentType<{ server?: any; onClose?: () => void; context?: DrawerActionContext }>;
  onClick?: (context: DrawerActionContext) => void;
  order?: number;
}

export interface PluginWidgetDefinition {
  id: string;
  pluginId: string;
  title: string;
  span?: number;
  component: React.ComponentType<{ overview?: any; servers?: any[]; context?: OverviewWidgetContext }>;
  order?: number;
}

export interface RegistrySnapshot {
  tabs: PluginTabDefinition[];
  drawerActions: PluginDrawerActionDefinition[];
  widgets: PluginWidgetDefinition[];
  errors: Record<string, string>;
  initialized: boolean;
}

export interface QYPluginSDK {
  version: string;
  modules: string[];
  components: {
    Button: React.ComponentType<any>;
    Badge: React.ComponentType<any>;
    Card: React.ComponentType<any>;
    Modal: React.ComponentType<any>;
    [key: string]: React.ComponentType<any>;
  };
  slots: string[];
  React: typeof React;
  ReactDOM: any;
  icons: Record<string, React.ComponentType<{ className?: string; size?: number }>>;
  api: {
    get: <T = any>(url: string) => Promise<T>;
    post: <T = any>(url: string, body?: any) => Promise<T>;
    delete: <T = any>(url: string) => Promise<T>;
  };
  registry: {
    registerTab: (tab: PluginTabDefinition) => () => void;
    registerDrawerAction: (action: PluginDrawerActionDefinition) => () => void;
    registerWidget: (widget: PluginWidgetDefinition) => () => void;
    unregisterTab: (tabId: string) => void;
    unregisterDrawerAction: (actionId: string) => void;
    unregisterWidget: (widgetId: string) => void;
    unregisterPlugin: (pluginId: string) => void;
    unregisterAllForPlugin: (pluginId: string) => void;
    getTabs: () => PluginTabDefinition[];
    getDrawerActions: () => PluginDrawerActionDefinition[];
    getWidgets: () => PluginWidgetDefinition[];
    subscribe: (listener: () => void) => () => void;
  };
}

export interface ActivePluginLifecycle {
  pluginId: string;
  version?: string;
  cleanups: Array<() => void>;
  module?: any;
  loadedAt: number;
}

export interface PluginModule {
  activate?: (sdk: QYPluginSDK) => void | (() => void) | Promise<void | (() => void)>;
  deactivate?: () => void | Promise<void>;
  default?: React.ComponentType<any>;
  [key: string]: any;
}

export interface PluginRepositoryItem {
  id: string;
  name: string;
  url: string;
  enabled: boolean;
  is_default: boolean;
  updated_at?: string;
  plugin_count?: number;
  last_error?: string;
}

export interface MarketPluginItem {
  id: string;
  name: string;
  version: string;
  description: string;
  author: string;
  category?: string;
  tags?: string[];
  homepage?: string;
  repository?: string;
  capabilities?: string[];
  min_host_version?: string;
  release_tag?: string;
  installed?: boolean;
  installed_version?: string;
  update_available?: boolean;
  repo_id?: string;
  repo_name?: string;
  repo_url?: string;
}

export interface MarketResponse {
  catalog_version?: string;
  updated_at?: string;
  cached?: boolean;
  repositories?: PluginRepositoryItem[];
  plugins: MarketPluginItem[];
}

export interface MirrorConfig {
  mirror_url: string;
  enabled: boolean;
}
