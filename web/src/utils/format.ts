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

export function getLatencyBadge(ms: number, isOnline: boolean = true) {
  if (!isOnline) {
    return {
      text: '离线',
      className: 'bg-slate-900 text-rose-400 border-slate-800',
      dotColor: 'bg-rose-500',
    };
  }
  if (ms <= 0) {
    return {
      text: '-- ms',
      className: 'bg-slate-900 text-slate-400 border-slate-800',
      dotColor: 'bg-slate-500',
    };
  }
  if (ms < 80) {
    return {
      text: `${ms}ms`,
      className: 'bg-slate-900 text-emerald-400 border-slate-800',
      dotColor: 'bg-emerald-400',
    };
  }
  if (ms < 200) {
    return {
      text: `${ms}ms`,
      className: 'bg-slate-900 text-amber-400 border-slate-800',
      dotColor: 'bg-amber-400',
    };
  }
  return {
    text: `${ms}ms`,
    className: 'bg-slate-900 text-rose-400 border-slate-800',
    dotColor: 'bg-rose-400',
  };
}

export function formatNetworkType(netType?: string, natRange?: string): string {
  switch (netType) {
    case 'dual_stack':
      return '双栈 Dual';
    case 'ipv4_nat':
      return natRange ? `NAT (${natRange})` : 'IPv4 NAT';
    case 'ipv6_only':
      return '仅 IPv6 (NAT64)';
    case 'ipv4_only':
    default:
      return '仅 IPv4';
  }
}

export interface ServerIPs {
  ipv4: string;
  ipv6: string;
  domain: string;
}

export function getServerIPs(server?: {
  host?: string;
  detected_ipv4?: string;
  detected_ipv6?: string;
}): ServerIPs {
  if (!server) return { ipv4: '', ipv6: '', domain: '' };

  let ipv4 = server.detected_ipv4 || '';
  let ipv6 = server.detected_ipv6 || '';
  const host = (server.host || '').trim();

  // If host is an IPv4 address
  if (!ipv4 && /^(\d{1,3}\.){3}\d{1,3}$/.test(host)) {
    ipv4 = host;
  }

  // If host is an IPv6 address
  if (!ipv6 && host.includes(':')) {
    ipv6 = host;
  }

  const isDomain = !ipv4 && !ipv6 && host.length > 0;

  return {
    ipv4,
    ipv6,
    domain: isDomain ? host : '',
  };
}


