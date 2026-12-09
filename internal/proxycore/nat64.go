package proxycore

// NAT64DNSScript 向 /etc/resolv.conf **追加**公共 NAT64 DNS 并去重。
//
// 必须是追加而非覆盖：/etc/resolv.conf 里通常还有 VPS 自配的 nameserver、
// search 域与 options，用 ">" 覆盖会把它们全部摧毁，导致节点既解析不了
// 自己的内网域名、也丢掉原有外网 DNS。
const NAT64DNSScript = `
for ns in "2a01:4f9:c010:3f02::1" "2a00:1098:2b::1" "2a00:1098:2c::1"; do
    grep -q "$ns" /etc/resolv.conf 2>/dev/null || echo "nameserver $ns" >> /etc/resolv.conf 2>/dev/null || true
done
`

// NAT64DNSScriptRevert 删除上述三个条目中「本次注入新增」的行。
// 只删新增行：原本就存在的 DNS 属于机器自身配置，不应被动到。
const NAT64DNSScriptRevert = `
for ns in "2a01:4f9:c010:3f02::1" "2a00:1098:2b::1" "2a00:1098:2c::1"; do
    grep -q "^nameserver $ns$" /etc/resolv.conf 2>/dev/null || continue
    tmp="/etc/resolv.conf.qy-tmp.$$"
    if grep -v "^nameserver $ns$" /etc/resolv.conf > "$tmp" 2>/dev/null; then
        cat "$tmp" > /etc/resolv.conf 2>/dev/null || true
    fi
    rm -f "$tmp" 2>/dev/null || true
done
`
