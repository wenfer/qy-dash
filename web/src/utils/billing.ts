/**
 * VPS 商家与账单续费管理辅助函数库
 */

export interface BillingCycleOption {
  value: string;
  label: string;
  shortLabel: string;
  months: number;
}

export const BILLING_CYCLES: BillingCycleOption[] = [
  { value: 'monthly', label: '月付', shortLabel: '月', months: 1 },
  { value: 'quarterly', label: '季付', shortLabel: '季', months: 3 },
  { value: 'semi_annually', label: '半年付', shortLabel: '半年', months: 6 },
  { value: 'annually', label: '年付', shortLabel: '年', months: 12 },
  { value: 'biennially', label: '两年付', shortLabel: '2年', months: 24 },
  { value: 'triennially', label: '三年付', shortLabel: '3年', months: 36 },
  { value: 'once', label: '一次性 / 永久', shortLabel: '永久', months: 0 },
];

export const COMMON_CURRENCIES = [
  { code: 'USD', symbol: '$', label: 'USD ($)' },
  { code: 'CNY', symbol: '¥', label: 'CNY (¥)' },
  { code: 'EUR', symbol: '€', label: 'EUR (€)' },
  { code: 'HKD', symbol: 'HK$', label: 'HKD (HK$)' },
  { code: 'JPY', symbol: '¥', label: 'JPY (¥)' },
  { code: 'GBP', symbol: '£', label: 'GBP (£)' },
];

export const COMMON_PROVIDERS = [
  '搬瓦工 (BandwagonHost)',
  'RackNerd',
  'DMIT',
  'Cloudflare',
  'DigitalOcean',
  'Linode',
  'Vultr',
  'Hetzner',
  '阿里云 (Alibaba Cloud)',
  '腾讯云 (Tencent Cloud)',
  '甲骨文 (Oracle Cloud)',
  '亚马逊云 (AWS)',
  'OVHcloud',
  'Contabo',
];

/**
 * 根据货币代码返回对应的货币符号
 */
export function getCurrencySymbol(code?: string): string {
  if (!code) return '$';
  const found = COMMON_CURRENCIES.find((c) => c.code.toUpperCase() === code.toUpperCase());
  return found ? found.symbol : code;
}

/**
 * 格式化资费与周期展示，如 "$49.99/年"、"¥99/月"
 */
export function formatPrice(price?: number, currency = 'USD', cycle?: string): string {
  if (price === undefined || price === null || isNaN(price)) return '';
  const sym = getCurrencySymbol(currency);
  const cycleOption = BILLING_CYCLES.find((c) => c.value === cycle);
  const cycleText = cycleOption ? (cycleOption.value === 'once' ? ' (一次性)' : `/${cycleOption.shortLabel}`) : '';
  // 如果价格是整数则保留整数字符，否则保留最多两位小数
  const priceStr = Number.isInteger(price) ? price.toString() : price.toFixed(2);
  return `${sym}${priceStr}${cycleText}`;
}

/**
 * 格式化 YYYY-MM-DD
 */
export function formatDateOnly(d: Date): string {
  const year = d.getFullYear();
  const month = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

/**
 * 根据起始日期与账单周期自动推算下一次到期时间（返回 YYYY-MM-DD 字符串）
 * 若起始日期在过去，会自动按账单周期步进至大于或等于参考日期（refDate）
 */
export function calculateNextDueDate(
  startDateStr: string,
  cycle: string,
  refDate = new Date()
): string {
  if (!startDateStr || !cycle || cycle === 'once') return '';

  const parsed = new Date(startDateStr);
  if (isNaN(parsed.getTime())) return '';

  const cycleOption = BILLING_CYCLES.find((c) => c.value === cycle);
  const monthsStep = cycleOption?.months || 12;
  if (monthsStep <= 0) return '';

  const refTime = new Date(refDate.getFullYear(), refDate.getMonth(), refDate.getDate()).getTime();
  const due = new Date(parsed.getFullYear(), parsed.getMonth(), parsed.getDate());

  // 至少前进一个周期
  due.setMonth(due.getMonth() + monthsStep);

  // 若仍旧早于参考日期，步进至下一次到期日（限制最多步进 600 次防止死循环）
  let count = 0;
  while (due.getTime() < refTime && count < 600) {
    due.setMonth(due.getMonth() + monthsStep);
    count++;
  }

  return formatDateOnly(due);
}

export interface RenewalInfo {
  hasExpiry: boolean;
  daysLeft: number;
  status: 'expired' | 'today' | 'warning' | 'normal' | 'permanent';
  badgeText: string;
  /**
   * 状态前缀标签（含中文冒号），用于在 badgeText 之前点明状态。
   * badgeText 本身已含状态语义时（如「已逾期 41 天」），此处留空避免重复。
   */
  statusLabel: string;
  dateFormatted: string;
  isWarning: boolean; // 是否处于提前 7 天提醒窗口（包含已逾期与今日到期）
}

/**
 * 计算 VPS 到期与续费倒计时状态（提前 7 天提醒）
 */
export function getRenewalInfo(expiresAt?: string | null, now = new Date()): RenewalInfo {
  if (!expiresAt) {
    return {
      hasExpiry: false,
      daysLeft: 0,
      status: 'permanent',
      badgeText: '未设到期日',
      statusLabel: '',
      dateFormatted: '',
      isWarning: false,
    };
  }

  const expDate = new Date(expiresAt);
  if (isNaN(expDate.getTime())) {
    return {
      hasExpiry: false,
      daysLeft: 0,
      status: 'permanent',
      badgeText: '未设到期日',
      statusLabel: '',
      dateFormatted: '',
      isWarning: false,
    };
  }

  // 抹平时间按日对齐计算天数差
  const expDay = new Date(expDate.getFullYear(), expDate.getMonth(), expDate.getDate());
  const nowDay = new Date(now.getFullYear(), now.getMonth(), now.getDate());

  const msPerDay = 1000 * 60 * 60 * 24;
  const daysLeft = Math.round((expDay.getTime() - nowDay.getTime()) / msPerDay);
  const dateFormatted = formatDateOnly(expDate);

  if (daysLeft < 0) {
    const overdueDays = Math.abs(daysLeft);
    return {
      hasExpiry: true,
      daysLeft,
      status: 'expired',
      badgeText: `已逾期 ${overdueDays} 天`,
      statusLabel: '',
      dateFormatted,
      isWarning: true,
    };
  }

  if (daysLeft === 0) {
    return {
      hasExpiry: true,
      daysLeft: 0,
      status: 'today',
      badgeText: '今日到期',
      statusLabel: '',
      dateFormatted,
      isWarning: true,
    };
  }

  if (daysLeft <= 7) {
    return {
      hasExpiry: true,
      daysLeft,
      status: 'warning',
      badgeText: `剩余 ${daysLeft} 天到期`,
      statusLabel: '7天续费提醒生效中：',
      dateFormatted,
      isWarning: true,
    };
  }

  return {
    hasExpiry: true,
    daysLeft,
    status: 'normal',
    badgeText: `${daysLeft} 天后到期`,
    statusLabel: '续费状态正常：',
    dateFormatted,
    isWarning: false,
  };
}
