// Return 0 when a NAT range has no unused port; never retry random picks forever.
export function randomDeploymentPort(natRange?: string, excluded: number[] = []): number {
  if (natRange) {
    const ports = new Set<number>();
    for (const part of natRange.split(',')) {
      const match = part.trim().match(/^(\d+)(?:\s*-\s*(\d+))?$/);
      if (!match) return 0;
      const start = Number(match[1]), end = Number(match[2] || match[1]);
      if (start < 1 || end > 65535 || end < start) return 0;
      for (let port = start; port <= end; port++) if (!excluded.includes(port)) ports.add(port);
    }
    const candidates = [...ports];
    return candidates[Math.floor(Math.random() * candidates.length)] || 0;
  }
  const candidates = Array.from({ length: 55000 }, (_, i) => i + 10000).filter((port) => !excluded.includes(port));
  return candidates[Math.floor(Math.random() * candidates.length)] || 0;
}
