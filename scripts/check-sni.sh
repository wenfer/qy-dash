#!/usr/bin/env bash
# ==============================================================================
# QY-DASH REALITY SNI 候选域名体检脚本
#
# 用途：验证 internal/xray/config.go 中 RecommendedSNIList 的每个域名是否
#       仍然适合作为 REALITY 伪装目标。CDN 的边缘节点策略会随时间调整，
#       建议每次发版前跑一遍。
#
# 原理：REALITY 通过域名回源（dest=SNI:443），且要求与目标站点协商出
#       HTTP/2。因此必须逐个解析 IP 验证 —— 只测一次可能恰好命中"支持 h2"
#       的好节点，掩盖掉其他边缘节点返回 ALPN 为空的问题。
#
# 判定标准：
#   OK   所有边缘节点均完成 TLS 1.3 握手 且 ALPN 协商出 h2  → 保留
#   MIX  部分节点失败或不返回 h2                      → 剔除
#   NX   域名解析不出任何 A 记录                        → 剔除
#
# 用法：scripts/check-sni.sh [域名...]
#       不带参数时检查 RecommendedSNIList 全量
# ==============================================================================
set -uo pipefail

# 从 Go 源码提取推荐列表，保证体检范围与代码始终一致
extract_default_list() {
  local file="internal/xray/config.go"
  [[ -f "$file" ]] || return 1
  sed -n '/^var RecommendedSNIList/,/^}/p' "$file" \
    | grep -oE '"[^"]+"' | tr -d '"'
}

DNS_SERVER="${DNS_SERVER:-1.1.1.1}"
MAX_IPS="${MAX_IPS:-6}"
declare -a PASSED=() FAILED=()

probe_domain() {
  local domain="$1"
  local ips=""
  ips=$(dig +short "$domain" @"$DNS_SERVER" 2>/dev/null | grep -E '^[0-9]+\.' | tr '\n' ' ')

  if [[ -z "${ips// /}" ]]; then
    printf "  %-34s %s\n" "$domain" "NX    域名解析不到 A 记录"
    FAILED+=("$domain (NXDOMAIN)")
    return
  fi

  # 边缘节点过多时均匀抽样，避免单域名耗时过长
  local -a all_ips=($ips)
  local -a sample_ips=()
  local step=1 count=${#all_ips[@]}
  if [[ $count -gt $MAX_IPS ]]; then
    step=$(( count / MAX_IPS ))
  fi
  local idx=0
  for ((i=0; i<count && ${#sample_ips[@]}<MAX_IPS; i+=step)); do
    sample_ips+=("${all_ips[$i]}")
  done

  local ok=0 h2=0 total=${#sample_ips[@]} detail=""
  local ip
  for ip in "${sample_ips[@]}"; do
    local out
    out=$(echo | openssl s_client -connect "$ip:443" -servername "$domain" \
                        -tls1_3 -alpn h2 2>/dev/null </dev/null)
    local ver alpn
    ver=$(grep -m1 "Protocol *:" <<<"$out" | awk '{print $2}')
    alpn=$(grep -m1 "ALPN protocol:" <<<"$out" | awk '{print $3}')
    if [[ "$ver" == "TLSv1.3" ]]; then
      ok=$((ok+1))
      if [[ "$alpn" == "h2" ]]; then
        h2=$((h2+1))
      else
        detail+=" ${ip}:${alpn:-none}"
      fi
    else
      detail+=" ${ip}:FAIL"
    fi
  done

  if [[ $ok -eq $total && $h2 -eq $total ]]; then
    printf "  %-34s %s\n" "$domain" "OK    ${h2}/${total} 节点 TLS1.3 + h2"
    PASSED+=("$domain")
  else
    printf "  %-34s %s\n" "$domain" "MIX   tls13=${ok}/${total} h2=${h2}/${total}${detail}"
    FAILED+=("$domain (仅 ${h2}/${total} 节点支持 h2)")
  fi
}

main() {
  local -a targets=("$@")
  if [[ ${#targets[@]} -eq 0 ]]; then
    targets=($(extract_default_list))
    if [[ ${#targets[@]} -eq 0 ]]; then
      echo "无法从 internal/xray/config.go 提取域名，请显式传入域名参数。" >&2
      exit 1
    fi
    echo "检查 RecommendedSNIList 全量 ${#targets[@]} 项（DNS: ${DNS_SERVER}）"
  else
    echo "检查指定 ${#targets[@]} 项（DNS: ${DNS_SERVER}）"
  fi
  echo

  local d
  for d in "${targets[@]}"; do
    probe_domain "$d"
  done

  echo
  echo "─────────────────────────────────────────────────────────"
  echo "通过 ${#PASSED[@]} 项 / 剔除 ${#FAILED[@]} 项"
  if [[ ${#FAILED[@]} -gt 0 ]]; then
    echo "需从 RecommendedSNIList 中移除："
    printf '  - %s\n' "${FAILED[@]}"
    exit 1
  fi
  echo "全部通过，无需改动。"
}

main "$@"