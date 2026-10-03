export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const k = 1024;
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  const i = Math.floor(Math.log(bytes) / Math.log(k));
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
}

export function formatSpeed(bytesPerSec: number): string {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 B/s';
  return formatBytes(bytesPerSec) + '/s';
}

export function formatUptime(seconds: number): string {
  if (!seconds || seconds <= 0) return '-';
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);

  if (d > 0) return `${d}天 ${h}小时`;
  if (h > 0) return `${h}小时 ${m}分`;
  return `${m}分钟`;
}

export function getLatencyBadge(ms: number) {
  if (ms <= 0) {
    return {
      text: '离线',
      className: 'bg-rose-500/10 text-rose-400 border-rose-500/30',
      dotColor: 'bg-rose-500',
    };
  }
  if (ms < 80) {
    return {
      text: `${ms}ms`,
      className: 'bg-emerald-500/10 text-emerald-400 border-emerald-500/30',
      dotColor: 'bg-emerald-400',
    };
  }
  if (ms < 200) {
    return {
      text: `${ms}ms`,
      className: 'bg-amber-500/10 text-amber-400 border-amber-500/30',
      dotColor: 'bg-amber-400',
    };
  }
  return {
    text: `${ms}ms`,
    className: 'bg-rose-500/10 text-rose-400 border-rose-500/30',
    dotColor: 'bg-rose-400',
  };
}
