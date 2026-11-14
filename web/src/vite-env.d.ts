/// <reference types="vite/client" />

// Side-effect CSS imports (TS 7 requires explicit module declarations for them)
declare module '*.css';

interface Window {
  __QY_PLUGIN_SDK__?: import('./plugins/types').QYPluginSDK;
}
