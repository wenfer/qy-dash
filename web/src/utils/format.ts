import { Server, ProbeStats } from '../types';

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
      className: 'bg-bad/10 text-bad border-bad/25',
      dotColor: "bg-bad",
    };
  }
  if (ms <= 0) {
    return {
      text: '-- ms',
      className: 'bg-slate-100 dark:bg-slate-800/80 text-slate-500 dark:text-slate-400 border-slate-200 dark:border-slate-700/60',
      dotColor: 'bg-slate-400 dark:bg-slate-500',
    };
  }
  if (ms < 80) {
    return {
      text: `${ms}ms`,
      className: 'bg-ok/10 text-ok border-ok/25',
      dotColor: "bg-ok",
    };
  }
  if (ms < 200) {
    return {
      text: `${ms}ms`,
      className: 'bg-warn/10 text-warn border-warn/25',
      dotColor: "bg-warn",
    };
  }
  return {
    text: `${ms}ms`,
    className: 'bg-bad/10 text-bad border-bad/25',
    dotColor: "bg-bad",
  };
}

export function formatNetworkType(netType?: string, natRange?: string): string {
  switch (netType) {
    case 'dual_stack':
      return '双栈';
    case 'ipv4_nat':
      return natRange ? `NAT (${natRange})` : 'IPv4 NAT';
    case 'ipv6_only':
      return '仅 IPv6 (NAT64)';
    case 'ipv4_only':
    default:
      return '仅 IPv4';
  }
}

/** 网络栈的极简英文标记，用于空间受限的表格标签。 */
export function shortNetworkType(netType?: string): string {
  switch (netType) {
    case 'dual_stack':
      return 'v4/6';
    case 'ipv4_nat':
      return 'NAT';
    case 'ipv6_only':
      return 'v6';
    case 'ipv4_only':
    default:
      return 'v4';
  }
}

/**
 * 把 /etc/os-release 的 PRETTY_NAME 压成短标识。
 *
 * Agent 上报的是完整发行版名（如 "Debian GNU/Linux 12 (bookworm)"），
 * 直接渲染会占满整列并撑破表格。这里只保留「发行版 + 版本号」主干，
 * 详细名称通过单元格 title 展示。
 */
export function formatOS(os?: string): string {
  if (!os) return 'Linux';
  let s = os.trim();

  // 去掉括号代号与发行版后缀噪声，如 "(bookworm)" "(Blue Onyx)" "(Workstation Edition)"
  s = s.replace(/\s*\(.*\)\s*$/g, '').trim();
  // 去除行内冗余的 GNU/Linux 与 release 噪声
  s = s.replace(/\s*GNU\/Linux\b/gi, '').trim();
  s = s.replace(/\s*release\b/gi, '').trim();
  if (!s) return 'Linux';

  // 常见特殊多词发行版优先收敛
  if (/^Red\s*Hat/i.test(s)) {
    const ver = s.match(/[vV]?([0-9][0-9.]*)/)?.[1] || '';
    return ver ? `RHEL ${ver.split('.')[0]}` : 'RHEL';
  }
  if (/^Amazon\s*Linux/i.test(s)) {
    const ver = s.match(/[vV]?([0-9][0-9.]*)/)?.[1] || '';
    return ver ? `Amazon ${ver.split('.')[0]}` : 'Amazon';
  }
  if (/^Oracle\s*Linux/i.test(s)) {
    const ver = s.match(/[vV]?([0-9][0-9.]*)/)?.[1] || '';
    return ver ? `Oracle ${ver.split('.')[0]}` : 'Oracle';
  }
  if (/^CentOS\s*Stream/i.test(s)) {
    const ver = s.match(/[vV]?([0-9][0-9.]*)/)?.[1] || '';
    return ver ? `CentOS ${ver.split('.')[0]}` : 'CentOS';
  }

  // 抽取版本号：允许行尾残留 LTS/ED 等后缀
  const m = s.match(/^(.*?)[\s]+[vV]?([0-9][0-9.]*)\b/);
  let name = m ? m[1].trim() : s;
  let ver = m ? m[2] : '';

  // 从名字里取短标识，剥离结尾的 Linux 冗余词
  name = name.replace(/\s+Linux$/i, '').trim();
  let short: string;
  if (/^Linux\b/i.test(name)) {
    const rest = name.replace(/^Linux\s+/i, '').trim();
    short = rest.match(/^([A-Za-z][A-Za-z0-9]*)/)?.[1] ?? 'Linux';
  } else {
    short = name.match(/^([A-Za-z][A-Za-z0-9]*)/)?.[1] ?? name;
  }
  if (!short) short = 'Linux';

  // 常见主流系统版本号规格收敛：
  // Ubuntu: 22.04.4 -> 22.04
  if (/^Ubuntu$/i.test(short) && ver) {
    const parts = ver.split('.');
    if (parts.length >= 2) ver = `${parts[0]}.${parts[1]}`;
  }
  // Debian: 12.5 -> 12
  if (/^Debian$/i.test(short) && ver) {
    ver = ver.split('.')[0];
  }
  // Alpine: 3.19.1 -> 3.19
  if (/^Alpine$/i.test(short) && ver) {
    const parts = ver.split('.');
    if (parts.length >= 2) ver = `${parts[0]}.${parts[1]}`;
  }

  return ver ? `${short} ${ver}` : short;
}

/** 架构收敛为短标签：amd64/x86_64 → x64，arm64/aarch64 → arm64。 */
export function formatArch(arch?: string): string {
  switch (arch?.toLowerCase()) {
    case 'amd64':
    case 'x86_64':
      return 'x64';
    case 'arm64':
    case 'aarch64':
      return 'arm64';
    case '386':
    case 'i386':
    case 'x86':
      return 'x86';
    case 'arm':
    case 'armv7l':
      return 'armv7';
    default:
      return arch || '';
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
  network_type?: string;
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

  // 严格依据网络类型过滤不可用单栈
  if (server.network_type === 'ipv6_only') {
    ipv4 = '';
  } else if (server.network_type === 'ipv4_only' || server.network_type === 'ipv4_nat') {
    ipv6 = '';
  }

  const isDomain = !ipv4 && !ipv6 && host.length > 0;

  return {
    ipv4,
    ipv6,
    domain: isDomain ? host : '',
  };
}

/**
 * 判断服务器是否在线。
 * 综合判定：
 * 1. server.status 必须为 'online'（服务端下发的状态为准，若心跳超时后端会自动置为 offline）。
 * 2. 如果存在 ProbeStats，需满足 ssh_reachable 为 true 且心跳时间戳在合理窗口内（防止前端停留在断开连接的历史帧，同时包容客户端与服务端轻微时钟差和后台标签页休眠）。
 */
export function isServerOnline(server?: Server | null, stats?: ProbeStats | null): boolean {
  if (!server) return false;
  if (server.status === 'offline' || server.status === 'unreachable') return false;
  if (stats) {
    if (stats.ssh_reachable === false) return false;
    if (stats.timestamp) {
      const ts = new Date(stats.timestamp).getTime();
      if (!isNaN(ts)) {
        const elapsed = Date.now() - ts;
        // 允许时钟误差、跨国弱网重传以及后台标签页降频休眠
        // 120 秒足够兜底长连接彻底断流，同时避免浏览标签休眠或轻微网络抖动导致误判
        if (elapsed > 120000) return false;
      }
    }
  }
  return server.status === 'online';
}

/**
 * 将时间戳格式化为友好的人类可读相对时间（如“刚刚”、“3 分钟前”、“2 小时前”）。
 */
export function formatRelativeTime(dateInput?: string | Date | null, emptyText = '从未上报'): string {
  if (!dateInput) return emptyText;
  const date = typeof dateInput === 'string' ? new Date(dateInput) : dateInput;
  if (!date || isNaN(date.getTime()) || date.getTime() <= 0) return emptyText === '从未上报' ? '未知时间' : emptyText;

  const now = Date.now();
  const diffSec = Math.floor((now - date.getTime()) / 1000);

  // 包容心跳调度采样间隔 (Agent 默认 3~6s)、网络传输往返延迟以及客户端与服务端 5~10 秒内的时钟误差，
  // 避免在 5 秒、6 秒与刚刚之间反复横跳抖动。
  if (diffSec < 15 && diffSec >= -15) return '刚刚';
  if (diffSec < 0) return '刚刚'; // 本地时钟超前于服务端时钟
  if (diffSec < 60) return `${diffSec} 秒前`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin} 分钟前`;
  const diffHour = Math.floor(diffMin / 60);
  if (diffHour < 24) return `${diffHour} 小时前`;
  const diffDay = Math.floor(diffHour / 24);
  if (diffDay < 30) return `${diffDay} 天前`;
  const diffMonth = Math.floor(diffDay / 30);
  if (diffMonth < 12) return `${diffMonth} 个月前`;
  return `${Math.floor(diffDay / 365)} 年前`;
}

/**
 * 格式化为标准年月日时分秒（YYYY-MM-DD HH:mm:ss）。
 */
export function formatDateTime(dateInput?: string | Date | null): string {
  if (!dateInput) return '-';
  const d = typeof dateInput === 'string' ? new Date(dateInput) : dateInput;
  if (!d || isNaN(d.getTime())) return '-';
  const pad = (n: number) => String(n).padStart(2, '0');
  const year = d.getFullYear();
  const month = pad(d.getMonth() + 1);
  const day = pad(d.getDate());
  const hour = pad(d.getHours());
  const min = pad(d.getMinutes());
  const sec = pad(d.getSeconds());
  return `${year}-${month}-${day} ${hour}:${min}:${sec}`;
}

/**
 * 综合提取主机的最后上报时间信息，返回时间对象、相对时间描述与完整时间描述。
 */
export function getLastReportInfo(
  server?: Server | null,
  stats?: ProbeStats | null
): {
  time: Date | null;
  relative: string;
  full: string;
} {
  const raw = stats?.timestamp || server?.last_reported_at;
  if (!raw) {
    return {
      time: null,
      relative: '从未上报',
      full: '尚未收到探针状态上报',
    };
  }
  const d = new Date(raw);
  if (isNaN(d.getTime())) {
    return {
      time: null,
      relative: '未知时间',
      full: '上报时间格式无效',
    };
  }
  return {
    time: d,
    relative: formatRelativeTime(d),
    full: formatDateTime(d),
  };
}

/**
 * 格式化 Xray 节点名称：按照国家代码拼接前缀，例如 "US" + "dedirock" -> "US-dedirock"。
 * 若名称已有该国家前缀（如 "US-dedirock" 或 "US_dedirock"），则避免重复拼接并规范化。
 */
export function formatNodeName(countryCode?: string, serverName?: string): string {
  const cc = (countryCode || '').trim().toUpperCase();
  const name = (serverName || '').trim();

  if (!cc) return name;
  if (!name) return cc;

  if (name.toUpperCase() === cc) return cc;

  if (name.length > cc.length && name.slice(0, cc.length).toUpperCase() === cc) {
    const nextChar = name[cc.length];
    if (nextChar === '-' || nextChar === '_' || nextChar === '.' || nextChar === ' ') {
      const rest = name.slice(cc.length + 1).replace(/^[-_. ]+/, '');
      return rest ? `${cc}-${rest}` : cc;
    }
    if (nextChar >= '0' && nextChar <= '9') {
      return `${cc}-${name.slice(cc.length)}`;
    }
  }

  return `${cc}-${name}`;
}

export function formatDiskTooltip(stats?: ProbeStats | null): string {
  const total = stats?.disk_total ?? 0;
  const used = stats?.disk_used ?? 0;
  const parts = stats?.disk_partitions;
  if (parts && parts.length > 1) {
    const lines = [
      `磁盘总计: ${formatBytes(used)} / ${formatBytes(total)}`,
      ...parts.map(
        (p) => `${p.mount_point}: ${formatBytes(p.used)} / ${formatBytes(p.total)} (${p.percent.toFixed(0)}%)`
      ),
    ];
    return lines.join('\n');
  }
  return `磁盘: ${formatBytes(used)} / ${formatBytes(total)}`;
}


