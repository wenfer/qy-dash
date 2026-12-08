import React from 'react';
import ReactDOM from 'react-dom/client';
import { App } from './App';
import './index.css';
import { initPluginSDK } from './plugins/sdk';
import { I18nProvider } from './i18n';
import { FeedbackProvider } from './components/FeedbackProvider';

// Initialize Host Plugin SDK on window.__QY_PLUGIN_SDK__ before app mounts
initPluginSDK();

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <I18nProvider>
      <FeedbackProvider>
        <App />
      </FeedbackProvider>
    </I18nProvider>
  </React.StrictMode>
);
