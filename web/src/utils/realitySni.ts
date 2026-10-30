export interface RealitySNIOption {
  domain: string;
  name: string;
  category: 'Apple' | 'CDN' | 'Tech';
}

export interface MeasuredSNI {
  domain: string;
  name: string;
  remote_ip: string;
  connect_ms: number;
  http_version: string;
  proximity: 'same_prefix_24' | 'same_prefix_16' | 'same_prefix_48' | 'same_prefix_32' | 'measured';
}

export const REALITY_SNI_PRESETS: RealitySNIOption[] = [
  { domain: 'www.apple.com', name: 'Apple 官网（备用）', category: 'Apple' },
  { domain: 'itunes.apple.com', name: 'iTunes CDN（备用）', category: 'Apple' },
  { domain: 'appldnld.apple.com', name: 'Apple 软件分发', category: 'Apple' },
  { domain: 'updates.cdn-apple.com', name: 'Apple 系统更新', category: 'Apple' },
  { domain: 'swdist.apple.com', name: 'Apple 软件分发节点', category: 'Apple' },
  { domain: 'gateway.icloud.com', name: 'iCloud 边缘网关', category: 'Apple' },
  { domain: 'www.icloud.com', name: 'iCloud 官网', category: 'Apple' },
  { domain: 'xp.apple.com', name: 'Apple 快速恢复', category: 'Apple' },
  { domain: 'www.yahoo.com', name: 'Yahoo 全球站（默认）', category: 'Tech' },
  { domain: 'cdn.jsdelivr.net', name: 'jsDelivr CDN（推荐）', category: 'CDN' },
  { domain: 'www.gstatic.com', name: 'Google 静态资源', category: 'CDN' },
  { domain: 'cp.cloudflare.com', name: 'Cloudflare 边缘节点', category: 'CDN' },
  { domain: 'www.cloudflare.com', name: 'Cloudflare 官网', category: 'CDN' },
  { domain: 'www.nvidia.com', name: '英伟达全球站', category: 'Tech' },
  { domain: 'www.lenovo.com', name: '联想全球站', category: 'Tech' },
];

export const DEFAULT_REALITY_SNI = 'www.yahoo.com';

export function describeSNIProximity(value: MeasuredSNI['proximity']): string {
  switch (value) {
    case 'same_prefix_24': return '同 IPv4 /24 网段';
    case 'same_prefix_16': return '同 IPv4 /16 网段';
    case 'same_prefix_48': return '同 IPv6 /48 网段';
    case 'same_prefix_32': return '同 IPv6 /32 网段';
    default: return '节点低延迟实测';
  }
}
