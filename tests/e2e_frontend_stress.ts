import React from 'react';
import { PluginExtensionRegistry } from '../web/src/plugins/registry';
import { PluginErrorBoundary } from '../web/src/plugins/PluginErrorBoundary';

let passed = 0;
let failed = 0;

function assert(condition: boolean, msg: string) {
  if (!condition) {
    console.error(`  FAIL: ${msg}`);
    failed++;
    throw new Error(msg);
  } else {
    console.log(`  PASS: ${msg}`);
    passed++;
  }
}

async function runTests() {
  console.log('=== Running Challenger 2 Empirical Stress Tests ===\n');

  // -------------------------------------------------------------
  // Test Suite 1: PluginExtensionRegistry Stress & Idempotency
  // -------------------------------------------------------------
  console.log('--- Test Suite 1: PluginExtensionRegistry Stress & Idempotency ---');
  {
    const reg = new PluginExtensionRegistry();
    let notifyCount = 0;
    const unsub = reg.subscribe(() => {
      notifyCount++;
    });

    const unreg1 = reg.registerTab({
      id: 'tab-1',
      pluginId: 'plugin-a',
      title: 'Tab 1',
      component: () => React.createElement('div', null, 'Tab 1 Content'),
    });

    const unreg2 = reg.registerDrawerAction({
      id: 'act-1',
      pluginId: 'plugin-a',
      title: 'Action 1',
      component: () => React.createElement('button', null, 'Action 1'),
    });

    const unreg3 = reg.registerWidget({
      id: 'widget-1',
      pluginId: 'plugin-a',
      title: 'Widget 1',
      component: () => React.createElement('div', null, 'Widget 1'),
    });

    assert(reg.getTabs().length === 1, 'Tabs count should be 1');
    assert(reg.getDrawerActions().length === 1, 'DrawerActions count should be 1');
    assert(reg.getWidgets().length === 1, 'Widgets count should be 1');
    assert(notifyCount === 3, `Expected 3 notifications, got ${notifyCount}`);

    // Idempotent unregister: call multiple times
    unreg1();
    unreg1();
    unreg1();
    assert(reg.getTabs().length === 0, 'Tab should be unregistered');
    assert(notifyCount === 4, `Expected 4 notifications after idempotent unregister, got ${notifyCount}`);

    // Unregister rest via unregisterAllForPlugin
    reg.unregisterAllForPlugin('plugin-a');
    assert(reg.getDrawerActions().length === 0, 'DrawerActions should be 0 after unregisterAll');
    assert(reg.getWidgets().length === 0, 'Widgets should be 0 after unregisterAll');

    // Calling unregisterAllForPlugin again on nonexistent plugin should be safe
    reg.unregisterAllForPlugin('plugin-a');
    reg.unregisterAllForPlugin('plugin-nonexistent');

    unsub();
  }

  // -------------------------------------------------------------
  // Test Suite 2: Listener Leak & High-Volume Churn
  // -------------------------------------------------------------
  console.log('\n--- Test Suite 2: Listener Leak & High-Volume Churn ---');
  {
    const reg = new PluginExtensionRegistry();
    const unsubs: Array<() => void> = [];

    // 1,000 listeners
    for (let i = 0; i < 1000; i++) {
      unsubs.push(reg.subscribe(() => {}));
    }
    // @ts-ignore: inspect private listeners
    assert(reg.listeners.size === 1000, `Expected 1000 listeners, got ${reg.listeners.size}`);

    // Clean up all
    for (const u of unsubs) {
      u();
    }
    // @ts-ignore
    assert(reg.listeners.size === 0, `Expected 0 listeners after unsubscribe, got ${reg.listeners.size}`);

    // High volume churn: 200 plugins registered and unregistered
    for (let i = 0; i < 200; i++) {
      const pid = `churn-plugin-${i}`;
      reg.registerTab({
        id: `tab-${i}`,
        pluginId: pid,
        title: `Tab ${i}`,
        component: () => null,
      });
      reg.registerDrawerAction({
        id: `act-${i}`,
        pluginId: pid,
        title: `Action ${i}`,
        component: () => null,
      });
      reg.registerWidget({
        id: `wid-${i}`,
        pluginId: pid,
        title: `Widget ${i}`,
        component: () => null,
      });
      reg.unregisterAllForPlugin(pid);
    }

    assert(reg.getTabs().length === 0, 'All tabs purged after churn');
    assert(reg.getDrawerActions().length === 0, 'All actions purged after churn');
    assert(reg.getWidgets().length === 0, 'All widgets purged after churn');
    // @ts-ignore
    assert(reg.pluginSlots.size === 0, `pluginSlots map should be empty, got ${reg.pluginSlots.size}`);
  }

  // -------------------------------------------------------------
  // Test Suite 3: App.tsx Active Tab Fallback Simulation
  // -------------------------------------------------------------
  console.log('\n--- Test Suite 3: Active Tab Fallback Simulation ---');
  {
    const reg = new PluginExtensionRegistry();
    let currentPage = 'plugin-metrics-tab';
    let hashLocation = '#/plugin/plugin-metrics-tab';

    // Register plugin tab
    const unreg = reg.registerTab({
      id: 'plugin-metrics-tab',
      pluginId: 'metrics-analyzer',
      title: 'Metrics Analyzer',
      component: () => React.createElement('div', null, 'Metrics View'),
    });

    let pluginTabs = reg.getTabs();
    assert(pluginTabs.length === 1, 'Plugin tab registered');

    // Simulate App.tsx render phase with active plugin tab
    const activePluginTab1 = pluginTabs.find((t) => t.id === currentPage);
    assert(activePluginTab1 !== undefined, 'Active plugin tab should be found');
    assert(activePluginTab1?.id === 'plugin-metrics-tab', 'Found correct tab');

    // Now plugin is disabled or crashes -> unloadPlugin executes
    unreg();
    reg.unregisterAllForPlugin('metrics-analyzer');
    pluginTabs = reg.getTabs();
    assert(pluginTabs.length === 0, 'Plugin tabs is now empty');

    // Simulate App.tsx render phase immediately after unregister (before useEffect runs)
    const activePluginTab2 = pluginTabs.find((t) => t.id === currentPage);
    assert(activePluginTab2 === undefined, 'Active tab no longer found in pluginTabs');

    // App.tsx render check: if activePluginTab is undefined and not subscriptions, it renders default servers view
    const renderedView = activePluginTab2
      ? 'plugin-component'
      : currentPage === 'subscriptions'
      ? 'subscriptions'
      : 'servers';
    assert(renderedView === 'servers', `Render immediately falls through to 'servers' view (got ${renderedView})`);

    // Simulate App.tsx useEffect fallback
    if (currentPage !== 'servers' && currentPage !== 'subscriptions') {
      const exists = pluginTabs.some((t) => t.id === currentPage);
      if (!exists) {
        currentPage = 'servers';
        hashLocation = '#/servers';
      }
    }

    assert(currentPage === 'servers', `Current page successfully fallen back to 'servers' (got ${currentPage})`);
    assert(hashLocation === '#/servers', `Hash location updated to '#/servers' (got ${hashLocation})`);
  }

  // -------------------------------------------------------------
  // Test Suite 4: Rapid Toggle & Race Condition Analysis
  // -------------------------------------------------------------
  console.log('\n--- Test Suite 4: Rapid Toggle & Race Condition Analysis ---');
  {
    // Test what happens in registry if duplicate tab IDs are registered
    const reg = new PluginExtensionRegistry();
    const unregA = reg.registerTab({
      id: 'duplicate-tab',
      pluginId: 'plugin-1',
      title: 'Tab Version 1',
      component: () => null,
    });

    const unregB = reg.registerTab({
      id: 'duplicate-tab',
      pluginId: 'plugin-1',
      title: 'Tab Version 2',
      component: () => null,
    });

    assert(reg.getTabs().length === 1, 'Map key deduplicates tabs to 1');
    assert(reg.getTabs()[0].title === 'Tab Version 2', 'Second registration overwrote first in Map');

    // If unregA (the older one) is called:
    unregA();
    assert(reg.getTabs().length === 0, 'Calling old unregister deletes the tab from Map');

    // Now if unregB is called:
    unregB();
    assert(reg.getTabs().length === 0, 'Calling second unregister is safe and idempotent');

    // Scenario B: Async interleaved Load vs Unload Race
    console.log('  Testing Async Interleaved Load vs Unload Race...');
    let activeState: { status: 'idle' | 'loading' | 'loaded' | 'unloaded' } = { status: 'idle' };
    const simulatedRegistry = new PluginExtensionRegistry();

    // Model loader without abort/cancel token:
    async function vulnerableLoad(pluginId: string, delayMs: number) {
      activeState.status = 'loading';
      // simulate network delay of dynamic import
      await new Promise((r) => setTimeout(r, delayMs));
      // registers slot without checking if unloaded in the interim
      simulatedRegistry.registerTab({
        id: `${pluginId}-tab`,
        pluginId,
        title: 'Vulnerable Tab',
        component: () => null,
      });
      activeState.status = 'loaded';
    }

    function vulnerableUnload(pluginId: string) {
      if (activeState.status === 'loaded') {
        simulatedRegistry.unregisterAllForPlugin(pluginId);
      }
      activeState.status = 'unloaded';
    }

    // Trigger load then immediate unload
    const loadPromise = vulnerableLoad('p-race', 50);
    // Unload arrives at t=10ms before load completes at t=50ms
    await new Promise((r) => setTimeout(r, 10));
    vulnerableUnload('p-race');
    await loadPromise;

    const leakOccurred = simulatedRegistry.getTabs().length > 0;
    console.log(`  Race condition outcome: leakOccurred = ${leakOccurred} (tabs in registry: ${simulatedRegistry.getTabs().length})`);
    assert(leakOccurred === true, 'Confirmed unhandled async race: tab registered despite interim unload');

    // Model robust loader with cancel token / in-flight tracking:
    console.log('  Testing Robust Loader with Abort/In-Flight Guard...');
    const robustRegistry = new PluginExtensionRegistry();
    const loadingTokens = new Map<string, number>();
    let currentToken = 0;

    async function robustLoad(pluginId: string, delayMs: number) {
      const token = ++currentToken;
      loadingTokens.set(pluginId, token);
      await new Promise((r) => setTimeout(r, delayMs));
      // Check if aborted or superseded
      if (loadingTokens.get(pluginId) !== token) {
        // Aborted! Do not register
        return false;
      }
      robustRegistry.registerTab({
        id: `${pluginId}-tab`,
        pluginId,
        title: 'Robust Tab',
        component: () => null,
      });
      loadingTokens.delete(pluginId);
      return true;
    }

    function robustUnload(pluginId: string) {
      // Cancel any in-flight load
      loadingTokens.delete(pluginId);
      robustRegistry.unregisterAllForPlugin(pluginId);
    }

    // Trigger robust load then immediate unload
    const robustLoadPromise = robustLoad('p-race-2', 50);
    await new Promise((r) => setTimeout(r, 10));
    robustUnload('p-race-2');
    const loadResult = await robustLoadPromise;

    assert(loadResult === false, 'Robust loader recognized interim unload and cancelled');
    assert(robustRegistry.getTabs().length === 0, 'Robust loader cleanly avoided orphan registration');
  }

  // -------------------------------------------------------------
  // Test Suite 5: PluginErrorBoundary Fault Isolation
  // -------------------------------------------------------------
  console.log('\n--- Test Suite 5: PluginErrorBoundary Fault Isolation ---');
  {
    // Check that PluginErrorBoundary class is properly exported and structured
    const boundary = new PluginErrorBoundary({ pluginId: 'test-p', componentName: 'TestComp' });
    assert(typeof boundary.componentDidCatch === 'function', 'ErrorBoundary has componentDidCatch');
    assert(typeof PluginErrorBoundary.getDerivedStateFromError === 'function', 'ErrorBoundary has getDerivedStateFromError');

    const errState = PluginErrorBoundary.getDerivedStateFromError(new Error('Subprocess IPC connection failed'));
    assert(errState.hasError === true, 'getDerivedStateFromError sets hasError = true');
    assert(errState.error?.message === 'Subprocess IPC connection failed', 'Preserves error message');
  }

  console.log(`\n========================================`);
  console.log(`Empirical Test Summary: ${passed} passed, ${failed} failed`);
  console.log(`========================================\n`);

  if (failed > 0) {
    process.exit(1);
  }
}

runTests().catch((e) => {
  console.error('Test run failed with error:', e);
  process.exit(1);
});
