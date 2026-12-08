import { useSyncExternalStore } from 'react';
import {
  PluginTabDefinition,
  PluginDrawerActionDefinition,
  PluginWidgetDefinition,
  RegistrySnapshot,
} from './types';

export class PluginExtensionRegistry {
  private tabs = new Map<string, PluginTabDefinition>();
  private drawerActions = new Map<string, PluginDrawerActionDefinition>();
  private widgets = new Map<string, PluginWidgetDefinition>();
  private pluginSlots = new Map<string, Set<{ type: 'tab' | 'action' | 'widget'; id: string }>>();
  private errors = new Map<string, string>();
  private initialized = false;
  private listeners = new Set<() => void>();

  private currentSnapshot: RegistrySnapshot = {
    tabs: [],
    drawerActions: [],
    widgets: [],
    errors: {},
    initialized: false,
  };

  constructor() {
    this.updateSnapshot();
  }

  private updateSnapshot() {
    const tabs = Array.from(this.tabs.values()).sort(
      (a, b) => (a.order ?? 100) - (b.order ?? 100)
    );
    const drawerActions = Array.from(this.drawerActions.values()).sort(
      (a, b) => (a.order ?? 100) - (b.order ?? 100)
    );
    const widgets = Array.from(this.widgets.values()).sort(
      (a, b) => (a.order ?? 100) - (b.order ?? 100)
    );
    const errors: Record<string, string> = {};
    this.errors.forEach((val, key) => {
      errors[key] = val;
    });

    this.currentSnapshot = {
      tabs,
      drawerActions,
      widgets,
      errors,
      initialized: this.initialized,
    };
  }

  public setInitialized(val: boolean): void {
    if (this.initialized === val) return;
    this.initialized = val;
    this.notify();
  }

  private notify() {
    this.updateSnapshot();
    this.listeners.forEach((listener) => {
      try {
        listener();
      } catch (e) {
        console.error('[PluginRegistry] Error in registry listener:', e);
      }
    });
  }

  private trackSlot(pluginId: string, type: 'tab' | 'action' | 'widget', id: string) {
    if (!this.pluginSlots.has(pluginId)) {
      this.pluginSlots.set(pluginId, new Set());
    }
    this.pluginSlots.get(pluginId)!.add({ type, id });
  }

  private untrackSlot(pluginId: string, type: 'tab' | 'action' | 'widget', id: string) {
    const set = this.pluginSlots.get(pluginId);
    if (!set) return;
    for (const item of set) {
      if (item.type === type && item.id === id) {
        set.delete(item);
        break;
      }
    }
    if (set.size === 0) {
      this.pluginSlots.delete(pluginId);
    }
  }

  public registerTab(tab: PluginTabDefinition): () => void {
    if (!tab || !tab.id || !tab.pluginId) {
      console.warn('[PluginRegistry] registerTab ignored invalid definition:', tab);
      return () => {};
    }
    this.tabs.set(tab.id, tab);
    this.trackSlot(tab.pluginId, 'tab', tab.id);
    this.notify();

    let unregistered = false;
    return () => {
      if (unregistered) return;
      unregistered = true;
      this.unregisterTab(tab.id);
    };
  }

  public unregisterTab(tabId: string): void {
    const tab = this.tabs.get(tabId);
    if (!tab) return;
    this.tabs.delete(tabId);
    this.untrackSlot(tab.pluginId, 'tab', tabId);
    this.notify();
  }

  public registerDrawerAction(action: PluginDrawerActionDefinition): () => void {
    if (!action || !action.id || !action.pluginId) {
      console.warn('[PluginRegistry] registerDrawerAction ignored invalid definition:', action);
      return () => {};
    }
    this.drawerActions.set(action.id, action);
    this.trackSlot(action.pluginId, 'action', action.id);
    this.notify();

    let unregistered = false;
    return () => {
      if (unregistered) return;
      unregistered = true;
      this.unregisterDrawerAction(action.id);
    };
  }

  public unregisterDrawerAction(actionId: string): void {
    const action = this.drawerActions.get(actionId);
    if (!action) return;
    this.drawerActions.delete(actionId);
    this.untrackSlot(action.pluginId, 'action', actionId);
    this.notify();
  }

  public registerWidget(widget: PluginWidgetDefinition): () => void {
    if (!widget || !widget.id || !widget.pluginId) {
      console.warn('[PluginRegistry] registerWidget ignored invalid definition:', widget);
      return () => {};
    }
    this.widgets.set(widget.id, widget);
    this.trackSlot(widget.pluginId, 'widget', widget.id);
    this.notify();

    let unregistered = false;
    return () => {
      if (unregistered) return;
      unregistered = true;
      this.unregisterWidget(widget.id);
    };
  }

  public unregisterWidget(widgetId: string): void {
    const widget = this.widgets.get(widgetId);
    if (!widget) return;
    this.widgets.delete(widgetId);
    this.untrackSlot(widget.pluginId, 'widget', widgetId);
    this.notify();
  }

  public unregisterAllForPlugin(pluginId: string): void {
    const slots = this.pluginSlots.get(pluginId);
    if (!slots && !this.errors.has(pluginId)) {
      // Also check maps defensively in case pluginSlots was not populated
      let changed = false;
      for (const [id, tab] of this.tabs) {
        if (tab.pluginId === pluginId) {
          this.tabs.delete(id);
          changed = true;
        }
      }
      for (const [id, act] of this.drawerActions) {
        if (act.pluginId === pluginId) {
          this.drawerActions.delete(id);
          changed = true;
        }
      }
      for (const [id, wid] of this.widgets) {
        if (wid.pluginId === pluginId) {
          this.widgets.delete(id);
          changed = true;
        }
      }
      if (changed) this.notify();
      return;
    }

    if (slots) {
      for (const slot of slots) {
        if (slot.type === 'tab') this.tabs.delete(slot.id);
        else if (slot.type === 'action') this.drawerActions.delete(slot.id);
        else if (slot.type === 'widget') this.widgets.delete(slot.id);
      }
      this.pluginSlots.delete(pluginId);
    }

    this.errors.delete(pluginId);
    this.notify();
  }

  public unregisterPlugin(pluginId: string): void {
    this.unregisterAllForPlugin(pluginId);
  }

  public setPluginError(pluginId: string, error: string): void {
    this.errors.set(pluginId, error);
    this.notify();
  }

  public clearPluginError(pluginId: string): void {
    if (this.errors.delete(pluginId)) {
      this.notify();
    }
  }

  public getTabs(): PluginTabDefinition[] {
    return this.currentSnapshot.tabs;
  }

  public getDrawerActions(): PluginDrawerActionDefinition[] {
    return this.currentSnapshot.drawerActions;
  }

  public getWidgets(): PluginWidgetDefinition[] {
    return this.currentSnapshot.widgets;
  }

  public getSnapshot = (): RegistrySnapshot => {
    return this.currentSnapshot;
  };

  public subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
}

export const pluginRegistry = new PluginExtensionRegistry();

export function usePluginSnapshot(): RegistrySnapshot {
  return useSyncExternalStore(pluginRegistry.subscribe, pluginRegistry.getSnapshot);
}

export function usePluginTabs(): PluginTabDefinition[] {
  const snapshot = usePluginSnapshot();
  return snapshot.tabs;
}

export function usePluginDrawerActions(): PluginDrawerActionDefinition[] {
  const snapshot = usePluginSnapshot();
  return snapshot.drawerActions;
}

export function usePluginWidgets(): PluginWidgetDefinition[] {
  const snapshot = usePluginSnapshot();
  return snapshot.widgets;
}

export function usePluginsInitialized(): boolean {
  const snapshot = usePluginSnapshot();
  return snapshot.initialized;
}

export function usePluginRegistry(): PluginExtensionRegistry {
  return pluginRegistry;
}
