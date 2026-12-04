import type { ServerWithStats, XrayNode } from '../types';

export const getProxyNodes = (item: ServerWithStats | null): XrayNode[] =>
  item?.nodes?.length ? item.nodes : item?.node ? [item.node] : [];

export const nodeTransport = (node: XrayNode): 'tcp' | 'udp' =>
  node.protocol === 'hysteria2' || node.transport?.startsWith('udp') ? 'udp' : 'tcp';

export const nodeProtocolLabel = (node: XrayNode) =>
  node.protocol === 'hysteria2'
    ? 'Hysteria2'
    : node.protocol === 'vless_reality'
    ? 'VLESS Reality'
    : node.protocol === 'anytls'
    ? 'AnyTLS'
    : node.protocol;

export const nodePortLabel = (node: XrayNode) =>
  `${nodeProtocolLabel(node)} · ${nodeTransport(node).toUpperCase()} :${node.listen_port}${
    node.port_hopping ? ` (跳跃 ${node.port_hopping})` : ''
  }`;

export const nodePortTargets = (item: ServerWithStats | null) =>
  [...new Set(getProxyNodes(item).map((node) => `${nodeTransport(node)}:${node.listen_port}`))].join(', ');
