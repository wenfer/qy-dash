import pkg from '../../package.json';

export const APP_VERSION = pkg.version;

/**
 * Compares two semantic version strings (e.g. "2.0.6" vs "2.0.5").
 * Returns:
 *   1 if v1 > v2
 *  -1 if v1 < v2
 *   0 if v1 === v2
 */
export function compareVersions(v1?: string | null, v2?: string | null): number {
  if (!v1 || !v2) {
    if (v1 && !v2) return 1;
    if (!v1 && v2) return -1;
    return 0;
  }

  const clean1 = v1.replace(/^v/i, '').trim();
  const clean2 = v2.replace(/^v/i, '').trim();

  if (clean1 === clean2) return 0;
  if (clean1 === 'dev' || clean2 === 'dev') return 0;

  const parts1 = clean1.split('.').map((p) => parseInt(p, 10) || 0);
  const parts2 = clean2.split('.').map((p) => parseInt(p, 10) || 0);

  const maxLen = Math.max(parts1.length, parts2.length);
  for (let i = 0; i < maxLen; i++) {
    const num1 = parts1[i] ?? 0;
    const num2 = parts2[i] ?? 0;
    if (num1 > num2) return 1;
    if (num1 < num2) return -1;
  }

  return 0;
}

/**
 * Returns true only if serverVersion is strictly greater than agentVersion.
 * In this condition, the "更新探针 Agent" button should be displayed.
 */
export function isAgentUpgradable(serverVersion: string, agentVersion?: string | null): boolean {
  if (!agentVersion) return false;
  if (agentVersion === 'dev' || serverVersion === 'dev') return false;
  return compareVersions(serverVersion, agentVersion) > 0;
}
