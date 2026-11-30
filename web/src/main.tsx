import React from 'react';
import ReactDOM from 'react-dom/client';
import { App } from './App';
import './index.css';
import { initPluginSDK } from './plugins/sdk';
import { initPluginLoader } from './plugins/loader';
import { I18nProvider } from './i18n';

// Initialize Host Plugin SDK on window.__QY_PLUGIN_SDK__ before app mounts
initPluginSDK();

// Discover and dynamically load enabled plugins
initPluginLoader();

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <I18nProvider>
      <App />
    </I18nProvider>
  </React.StrictMode>
);
