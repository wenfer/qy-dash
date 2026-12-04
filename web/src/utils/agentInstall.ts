export interface BuildAgentInstallOptions {
  serverUrl: string;
  secret: string;
  nodeId: string;
  nodeName?: string;
  useSudo?: boolean;
  stealthReport?: boolean;
  stealthNoTunnel?: boolean;
  serviceName?: string;
}

export interface AgentInstallCommands {
  curlCommand: string;
  wgetCommand: string;
  dockerCommand: string;
}

const SAFE_UNQUOTED_RE = /^[A-Za-z0-9._:/-]+$/;

const formatShellArg = (value: string): string => {
  if (!value) return "''";
  if (SAFE_UNQUOTED_RE.test(value)) return value;
  return `'${value.replace(/'/g, "'\\''")}'`;
};

/** 生成与 Go Agent 端一致的 16 位十六进制节点唯一编码 */
export const generateNodeClientId = (): string => {
  const bytes = new Uint8Array(8);
  if (typeof window !== 'undefined' && window.crypto?.getRandomValues) {
    window.crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i += 1) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
};

export const buildAgentInstallCommands = ({
  serverUrl,
  secret,
  nodeId,
  nodeName,
  useSudo = false,
  stealthReport = false,
  stealthNoTunnel = false,
  serviceName,
}: BuildAgentInstallOptions): AgentInstallCommands => {
  const cleanUrl = serverUrl.trim().replace(/\/+$/, '');
  const idFlag = nodeId.trim() ? ` --id ${formatShellArg(nodeId.trim())}` : '';
  const nameFlag = nodeName?.trim() ? ` --name ${formatShellArg(nodeName.trim())}` : '';
  const stealthFlag = stealthReport ? (stealthNoTunnel ? ' --stealth-no-tunnel' : ' --stealth') : '';
  const cleanSvc = serviceName?.trim() || '';
  const svcFlag = cleanSvc && cleanSvc !== 'qy-agent' ? ` --service-name ${formatShellArg(cleanSvc)}` : '';
  const args = `--server ${formatShellArg(cleanUrl)} --secret ${formatShellArg(secret)}${idFlag}${nameFlag}${stealthFlag}`;
  const sudoSh = useSudo ? 'sudo ' : '';

  return {
    curlCommand: `curl -fsSL ${cleanUrl}/install.sh | ${sudoSh}sh -s -- ${args}${svcFlag}`,
    wgetCommand: `wget -qO- ${cleanUrl}/install.sh | ${sudoSh}sh -s -- ${args}${svcFlag}`,
    dockerCommand: `${sudoSh}docker run -d --name qy-dash-agent --restart always --net=host ghcr.io/wenfer/qy-dash:latest /app/qy-dash-agent ${args}`,
  };
};
