import type { XrayNode } from '../types';
import { nodeProtocolLabel, nodeTransport } from './proxyNodes';

export const MASKED_IPV4 = '***.***.***.***';
export const MASKED_IPV6 = '****:****:****::****';
export const MASKED_DOMAIN = '***.***.***';
export const MASKED_PORT = '****';

export const maskIPv4 = (value?: string): string => (value ? MASKED_IPV4 : '');

export const maskIPv6 = (value?: string): string => (value ? MASKED_IPV6 : '');

export const maskDomain = (value?: string): string => (value ? MASKED_DOMAIN : '');

export const maskHost = (value?: string): string => {
  if (!value) return '';
  if (value.includes(':')) return MASKED_IPV6;
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(value.trim())) return MASKED_IPV4;
  return MASKED_DOMAIN;
};

export const maskNodePortLabel = (node: XrayNode): string =>
  `${nodeProtocolLabel(node)} · ${nodeTransport(node).toUpperCase()} :${MASKED_PORT}`;
