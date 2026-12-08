import React from 'react';
import { requestJson } from '../utils/api';
import { pluginRegistry } from './registry';
import { initPluginSDK } from './sdk';
import { PluginItem, PluginManifest, ActivePluginLifecycle, PluginModule } from './types';
import { PluginErrorBoundary } from './PluginErrorBoundary';

const activePlugins = new Map<string, ActivePluginLifecycle>();
let inflightInitPromise: Promise<void> | null = null;

/**
 * Resolves the backend asset URL for a plugin's ESM bundle.
 * Backend route in plugin_handlers.go serves /api/v1/plugins/:id/ui/:relPath
 * from filepath.Join(rootDir, "ui", relPath).
 */
export function resolvePluginBundleUrl(plugin: PluginItem): string | null {
  const manifest: PluginManifest | undefined = plugin.manifest || undefined;
  let entry = manifest?.frontend?.esm || manifest?.ui?.entrypoint;
  if (!entry && plugin.ui_bundle_path) {
    const parts = plugin.ui_bundle_path.split(/[/\\]/);
    entry = parts[parts.length - 1];
  }
  if (!entry) return null;

  // Normalize: strip leading ./ and ui/
  let cleanEntry = entry.replace(/^\.\//, '');
  if (cleanEntry.startsWith('ui/')) {
    cleanEntry = cleanEntry.substring(3);
  }

  // Cache buster & version tagging for browser native module cache
  const versionTag = plugin.version ? `v=${encodeURIComponent(plugin.version)}` : '';
  const cacheBuster = `_t=${Date.now()}`;
  const query = [versionTag, cacheBuster].filter(Boolean).join('&');

  return `/api/v1/plugins/${encodeURIComponent(plugin.id)}/ui/${cleanEntry}?${query}`;
}

/**
 * Dual-strategy native ESM dynamic import.
 * Evaluates dynamic import in runtime scope using `new Function` to bypass Vite/Rollup
 * AST static analysis during production builds, with fallback to `import(/* @vite-ignore * / url)`.
 */
export async function dynamicImportESM<T = any>(url: string): Promise<T> {
  try {
    const dynamicImporter = new Function('specifier', 'return import(specifier);');
    return await dynamicImporter(url);
  } catch (err: unknown) {
    if (err instanceof EvalError || (err as any)?.name === 'EvalError') {
      /* @vite-ignore */
      return await import(/* @vite-ignore */ url);
    }
    throw err;
  }
}

/**
 * Loads and hot-mounts an enabled plugin into the host UI.
 */
export async function loadPlugin(plugin: PluginItem): Promise<boolean> {
  // If already loaded, unload cleanly first
  if (activePlugins.has(plugin.id)) {
    unloadPlugin(plugin.id);
  }

  if (plugin.status !== 'ENABLED') {
    return false;
  }

  const bundleUrl = resolvePluginBundleUrl(plugin);
  if (!bundleUrl) {
    // Backend-only plugin with no frontend bundle
    return true;
  }

  const sdk = initPluginSDK();
  const cleanups: Array<() => void> = [];

  try {
    console.info(`[PluginLoader] Dynamically importing ESM bundle for "${plugin.id}" from ${bundleUrl}`);
    const module: PluginModule = await dynamicImportESM(bundleUrl);

    // 1. Module-level activate() hook
    if (typeof module.activate === 'function') {
      const activateResult = await module.activate(sdk);
      if (typeof activateResult === 'function') {
        cleanups.push(activateResult);
      }
    }

    // 2. Manifest-driven Extension Point Registration
    const extPoints = plugin.manifest?.frontend?.extension_points;
    const uiConfig = plugin.manifest?.ui;

    // Navigation Tabs
    const tabs = extPoints?.navigation_tabs || uiConfig?.tabs;
    if (Array.isArray(tabs) && tabs.length > 0) {
      for (const tabDef of tabs) {
        const RawComponent = (tabDef.component && module[tabDef.component]) || module.default;
        if (RawComponent) {
          const SandboxedComponent: React.FC<any> = (props) =>
            React.createElement(
              PluginErrorBoundary,
              { pluginId: plugin.id, componentName: tabDef.title || tabDef.id },
              React.createElement(RawComponent, props)
            );
          const unregister = sdk.registry.registerTab({
            id: tabDef.id,
            pluginId: plugin.id,
            title: tabDef.title || plugin.name,
            icon: tabDef.icon,
            component: SandboxedComponent,
          });
          cleanups.push(unregister);
        }
      }
    }

    // Drawer Actions
    const drawerActions = extPoints?.drawer_actions;
    if (Array.isArray(drawerActions) && drawerActions.length > 0) {
      for (const actionDef of drawerActions) {
        const RawComponent = (actionDef.component && module[actionDef.component]) || module.default;
        if (RawComponent) {
          const SandboxedComponent: React.FC<any> = (props) =>
            React.createElement(
              PluginErrorBoundary,
              { pluginId: plugin.id, componentName: actionDef.title || actionDef.id },
              React.createElement(RawComponent, props)
            );
          const unregister = sdk.registry.registerDrawerAction({
            id: actionDef.id,
            pluginId: plugin.id,
            title: actionDef.title,
            icon: actionDef.icon,
            component: SandboxedComponent,
          });
          cleanups.push(unregister);
        }
      }
    }

    // Overview Widgets
    const widgets = extPoints?.overview_widgets || uiConfig?.widgets;
    if (Array.isArray(widgets) && widgets.length > 0) {
      for (const widgetDef of widgets) {
        const RawComponent = (widgetDef.component && module[widgetDef.component]) || module.default;
        if (RawComponent) {
          const SandboxedComponent: React.FC<any> = (props) =>
            React.createElement(
              PluginErrorBoundary,
              { pluginId: plugin.id, componentName: widgetDef.title || widgetDef.id },
              React.createElement(RawComponent, props)
            );
          const unregister = sdk.registry.registerWidget({
            id: widgetDef.id,
            pluginId: plugin.id,
            title: widgetDef.title,
            span: widgetDef.span || 1,
            component: SandboxedComponent,
          });
          cleanups.push(unregister);
        }
      }
    }

    // Fallback: If no extension points configured in manifest but module.default exists
    if (cleanups.length === 0 && typeof module.default === 'function') {
      const DefaultComp = module.default;
      const SandboxedComponent: React.FC<any> = (props) =>
        React.createElement(
          PluginErrorBoundary,
          { pluginId: plugin.id, componentName: plugin.name },
          React.createElement(DefaultComp, props)
        );
      const unregister = sdk.registry.registerTab({
        id: `${plugin.id}-tab`,
        pluginId: plugin.id,
        title: plugin.name,
        icon: 'Activity',
        component: SandboxedComponent,
      });
      cleanups.push(unregister);
    }

    activePlugins.set(plugin.id, {
      pluginId: plugin.id,
      version: plugin.version,
      cleanups,
      module,
      loadedAt: Date.now(),
    });

    pluginRegistry.clearPluginError(plugin.id);
    console.info(`[PluginLoader] Successfully hot-mounted plugin "${plugin.id}" (${cleanups.length} slots registered)`);
    return true;
  } catch (err: unknown) {
    const errorMsg = err instanceof Error ? err.message : String(err);
    console.error(`[PluginLoader] Error caught while loading plugin "${plugin.id}":`, err);
    pluginRegistry.setPluginError(plugin.id, errorMsg);
    return false;
  }
}

/**
 * Hot-unmounts a plugin, cleanly removing all its extension points from DOM and registry.
 */
export function unloadPlugin(pluginId: string): void {
  const lifecycle = activePlugins.get(pluginId);
  if (!lifecycle) {
    pluginRegistry.unregisterAllForPlugin(pluginId);
    return;
  }

  console.info(`[PluginLoader] Hot-unmounting plugin "${pluginId}"...`);

  // Execute all registered cleanups in reverse order
  for (let i = lifecycle.cleanups.length - 1; i >= 0; i--) {
    try {
      lifecycle.cleanups[i]();
    } catch (e) {
      console.error(`[PluginLoader] Error during cleanup for plugin "${pluginId}":`, e);
    }
  }

  // Invoke module deactivate hook if present
  if (lifecycle.module && typeof lifecycle.module.deactivate === 'function') {
    try {
      lifecycle.module.deactivate();
    } catch (e) {
      console.error(`[PluginLoader] Error in deactivate() for plugin "${pluginId}":`, e);
    }
  }

  // Ensure registry is completely clean for this plugin
  pluginRegistry.unregisterAllForPlugin(pluginId);
  activePlugins.delete(pluginId);
  console.info(`[PluginLoader] Plugin "${pluginId}" unmounted successfully`);
}

/**
 * Unmounts all currently active plugins and resets registry initialization state.
 */
export function unloadAllPlugins(): void {
  inflightInitPromise = null;
  for (const pluginId of Array.from(activePlugins.keys())) {
    unloadPlugin(pluginId);
  }
  pluginRegistry.setInitialized(false);
}

/**
 * Re-fetches enabled plugins from /api/v1/plugins and mounts them.
 */
export async function initPluginLoader(): Promise<void> {
  if (inflightInitPromise) {
    return inflightInitPromise;
  }
  inflightInitPromise = (async () => {
    try {
      const plugins = await requestJson<PluginItem[]>('/api/v1/plugins?status=ENABLED', undefined, '获取插件列表失败');
      const enabled = Array.isArray(plugins) ? plugins.filter((p) => p.status === 'ENABLED') : [];
      await Promise.allSettled(enabled.map((p) => loadPlugin(p)));
    } catch (err) {
      console.error('[PluginLoader] Failed to initialize plugin loader:', err);
    } finally {
      pluginRegistry.setInitialized(true);
      inflightInitPromise = null;
    }
  })();
  return inflightInitPromise;
}

export function isPluginActive(pluginId: string): boolean {
  return activePlugins.has(pluginId);
}

export function getActivePluginIds(): string[] {
  return Array.from(activePlugins.keys());
}
