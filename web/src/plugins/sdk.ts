import React from 'react';
import ReactDOM from 'react-dom/client';
import { PLUGIN_ICON_MAP } from '../utils/pluginIcons';
import { Button, Badge, Card, Modal } from './components/ui';
import { pluginRegistry } from './registry';
import { requestJson, requestPostJson, requestDelete } from '../utils/api';
import { QYPluginSDK } from './types';

export function createPluginSDK(): QYPluginSDK {
  const sdk: QYPluginSDK = {
    version: '1.0.0',
    modules: ['React', 'ReactDOM', 'icons', 'api'],
    components: {
      Button,
      Badge,
      Card,
      Modal,
    },
    slots: ['navigation_tabs', 'drawer_actions', 'overview_widgets'],
    React,
    ReactDOM,
    icons: PLUGIN_ICON_MAP as any,
    api: {
      get: <T = any>(url: string) => requestJson<T>(url),
      post: <T = any>(url: string, body?: any) => requestPostJson<T>(url, body),
      delete: <T = any>(url: string) => requestDelete(url) as Promise<T>,
    },
    registry: {
      registerTab: (tab) => pluginRegistry.registerTab(tab),
      registerDrawerAction: (action) => pluginRegistry.registerDrawerAction(action),
      registerWidget: (widget) => pluginRegistry.registerWidget(widget),
      unregisterTab: (tabId) => pluginRegistry.unregisterTab(tabId),
      unregisterDrawerAction: (actionId) => pluginRegistry.unregisterDrawerAction(actionId),
      unregisterWidget: (widgetId) => pluginRegistry.unregisterWidget(widgetId),
      unregisterPlugin: (pluginId) => pluginRegistry.unregisterPlugin(pluginId),
      unregisterAllForPlugin: (pluginId) => pluginRegistry.unregisterAllForPlugin(pluginId),
      getTabs: () => pluginRegistry.getTabs(),
      getDrawerActions: () => pluginRegistry.getDrawerActions(),
      getWidgets: () => pluginRegistry.getWidgets(),
      subscribe: (listener) => pluginRegistry.subscribe(listener),
    },
  };

  return sdk;
}

let initializedSDK: QYPluginSDK | null = null;

export function initPluginSDK(): QYPluginSDK {
  if (typeof window !== 'undefined') {
    if (!initializedSDK) {
      initializedSDK = createPluginSDK();
      (window as any).__QY_PLUGIN_SDK__ = initializedSDK;
    }
  }
  return initializedSDK!;
}

export function getPluginSDK(): QYPluginSDK {
  if (!initializedSDK && typeof window !== 'undefined' && (window as any).__QY_PLUGIN_SDK__) {
    initializedSDK = (window as any).__QY_PLUGIN_SDK__;
  }
  return initializedSDK || initPluginSDK();
}
