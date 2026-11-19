import pkg from '../../package.json';

export const APP_VERSION = pkg.version;

/**
 * Parses a version string into an array of numeric segments.
 * Supports:
 *   - CalVer 8-digit format: YYYYWWNN (Year 4 digits, Week 2 digits, Seq 2 digits, e.g. "20264701" -> [2026, 47, 1])
 *   - Semantic versioning: e.g. "2.2.55" -> [2, 2, 55]
 *   - Dot-separated CalVer: e.g. "2026.47.01" -> [2026, 47, 1]
 */
function parseVersionParts(v?: string | null): number[] {
  if (!v) return [];
  const clean = v.replace(/^v/i, '').trim();
  if (!clean || clean === 'dev') return [];

  // 8-digit CalVer: YYYYWWNN
  if (/^\d{8}$/.test(clean)) {
    const year = parseInt(clean.slice(0, 4), 10);
    const week = parseInt(clean.slice(4, 6), 10);
    const seq = parseInt(clean.slice(6, 8), 10);
    return [year, week, seq];
  }

  return clean.split('.').map((p) => parseInt(p, 10) || 0);
}

/**
 * Compares two version strings (supports CalVer e.g. "20264701" and SemVer e.g. "2.2.55").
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

  const parts1 = parseVersionParts(clean1);
  const parts2 = parseVersionParts(clean2);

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
