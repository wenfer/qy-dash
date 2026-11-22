export interface TerminalSharePromptOptions {
  serverName: string;
  serverHost?: string;
  expiresAt?: string;
  webUrl: string;
  apiExecUrl: string;
}

export const buildTerminalShareCurl = (apiExecUrl: string, multiline = false): string => {
  if (!apiExecUrl) return '';
  if (multiline) {
    return `curl -s -X POST "${apiExecUrl}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"command": "uname -a && ip a"}'`;
  }
  return `curl -s -X POST "${apiExecUrl}" -H "Content-Type: application/json" -d '{"command": "uname -a && ip a"}'`;
};

export const buildTerminalSharePrompt = ({
  serverName,
  serverHost,
  expiresAt,
  webUrl,
  apiExecUrl,
}: TerminalSharePromptOptions): string => {
  if (!apiExecUrl) return '';
  const hostDisplay = serverHost ? `${serverName} (${serverHost})` : serverName;
  const expiryDisplay = expiresAt ? new Date(expiresAt).toLocaleString() : '见终端页';
  const curlBlock = buildTerminalShareCurl(apiExecUrl, true);

  return `这台服务器的临时命令执行与终端入口（有效期至 ${expiryDisplay}）：

主机：${hostDisplay}
执行接口：POST ${apiExecUrl}
网页终端：${webUrl}

curl 示例：
${curlBlock}

返回 JSON：{"output": "...", "exit_code": 0, "duration_ms": 128}`;
};
