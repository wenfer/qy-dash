var e=(e,t=!1)=>e?t?`curl -s -X POST "${e}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"command": "uname -a && ip a"}'`:`curl -s -X POST "${e}" -H "Content-Type: application/json" -d '{"command": "uname -a && ip a"}'`:``,t=({serverName:t,serverHost:n,expiresAt:r,webUrl:i,apiExecUrl:a})=>{if(!a)return``;let o=n?`${t} (${n})`:t;return`这台服务器的临时命令执行与终端入口（有效期至 ${r?new Date(r).toLocaleString():`见终端页`}）：

主机：${o}
执行接口：POST ${a}
网页终端：${i}

curl 示例：
${e(a,!0)}

返回 JSON：{"output": "...", "exit_code": 0, "duration_ms": 128}`};export{t as n,e as t};