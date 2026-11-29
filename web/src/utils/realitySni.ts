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
  { domain: 'cdn.jsdelivr.net', name: 'jsDelivr CDN（默认推荐）', category: 'CDN' },
  { domain: 'www.fastly.com', name: 'Fastly 全球边缘', category: 'CDN' },
  { domain: 'pypi.org', name: 'PyPI 官方源（Fastly）', category: 'CDN' },
  { domain: 'www.gstatic.com', name: 'Google 静态资源', category: 'CDN' },
  { domain: 'cp.cloudflare.com', name: 'Cloudflare 连通性服务', category: 'CDN' },
  { domain: 'www.cloudflare.com', name: 'Cloudflare 官网', category: 'CDN' },
  { domain: 'www.nvidia.com', name: 'NVIDIA 全球站（低特征推荐）', category: 'Tech' },
  { domain: 'www.amd.com', name: 'AMD 全球站（低特征推荐）', category: 'Tech' },
  { domain: 'www.lenovo.com', name: 'Lenovo 全球站', category: 'Tech' },
  { domain: 'www.samsung.com', name: 'Samsung 全球站', category: 'Tech' },
  { domain: 'www.asus.com', name: 'ASUS 全球站', category: 'Tech' },
  { domain: 'www.sony.com', name: 'Sony 全球站', category: 'Tech' },
  { domain: 'www.python.org', name: 'Python 官方站', category: 'Tech' },
  { domain: 'aws.amazon.com', name: 'AWS 官网', category: 'Tech' },
  { domain: 'azure.microsoft.com', name: 'Microsoft Azure', category: 'Tech' },
  { domain: 'download.microsoft.com', name: 'Microsoft 下载分发', category: 'Tech' },
  { domain: 'www.oracle.com', name: 'Oracle 官网', category: 'Tech' },
  { domain: 'www.cisco.com', name: 'Cisco 官网', category: 'Tech' },
  { domain: 'www.redhat.com', name: 'Red Hat 官网', category: 'Tech' },
  { domain: 'www.hashicorp.com', name: 'HashiCorp 官网', category: 'Tech' },
  { domain: 'www.apple.com', name: 'Apple 官网（备用）', category: 'Apple' },
  { domain: 'itunes.apple.com', name: 'iTunes CDN（备用）', category: 'Apple' },
  { domain: 'appldnld.apple.com', name: 'Apple 软件分发（备用）', category: 'Apple' },
  { domain: 'updates.cdn-apple.com', name: 'Apple 系统更新（备用）', category: 'Apple' },
  { domain: 'swdist.apple.com', name: 'Apple 软件分发节点（备用）', category: 'Apple' },
  { domain: 'gateway.icloud.com', name: 'iCloud 边缘网关（备用）', category: 'Apple' },
  { domain: 'www.icloud.com', name: 'iCloud 官网（备用）', category: 'Apple' },
  { domain: 'xp.apple.com', name: 'Apple 快速恢复（备用）', category: 'Apple' },
];

export const DEFAULT_REALITY_SNI = 'cdn.jsdelivr.net';

export function describeSNIProximity(value: MeasuredSNI['proximity']): string {
  switch (value) {
    case 'same_prefix_24': return '同 IPv4 /24 网段';
    case 'same_prefix_16': return '同 IPv4 /16 网段';
    case 'same_prefix_48': return '同 IPv6 /48 网段';
    case 'same_prefix_32': return '同 IPv6 /32 网段';
    default: return '节点低延迟实测';
  }
}
