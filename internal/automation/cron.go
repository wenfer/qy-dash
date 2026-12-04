package automation

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSchedule 表示标准 5 段 Cron 表达式解析后的时间集合。
type CronSchedule struct {
	Expr        string
	minute      [60]bool
	hour        [24]bool
	dom         [32]bool // 1..31
	month       [13]bool // 1..12
	dow         [7]bool  // 0..6 (0=Sunday)
	domWildcard bool
	dowWildcard bool
}

// ParseCron 解析标准 5 段 Cron 表达式 (minute hour dom month dow) 或常见别名。
func ParseCron(expr string) (*CronSchedule, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return nil, fmt.Errorf("Cron 表达式不能为空")
	}

	switch strings.ToLower(trimmed) {
	case "@hourly":
		trimmed = "0 * * * *"
	case "@daily", "@midnight":
		trimmed = "0 0 * * *"
	case "@weekly":
		trimmed = "0 0 * * 0"
	case "@monthly":
		trimmed = "0 0 1 * *"
	}

	fields := strings.Fields(trimmed)
	if len(fields) != 5 {
		return nil, fmt.Errorf("Cron 表达式必须包含 5 个字段 (分 时 日 月 周): %q", expr)
	}

	s := &CronSchedule{
		Expr:        strings.TrimSpace(expr),
		domWildcard: fields[2] == "*",
		dowWildcard: fields[4] == "*",
	}

	if err := parseCronField(fields[0], 0, 59, false, s.minute[:]); err != nil {
		return nil, fmt.Errorf("Cron 分钟字段无效 (%s): %w", fields[0], err)
	}
	if err := parseCronField(fields[1], 0, 23, false, s.hour[:]); err != nil {
		return nil, fmt.Errorf("Cron 小时字段无效 (%s): %w", fields[1], err)
	}
	if err := parseCronField(fields[2], 1, 31, false, s.dom[:]); err != nil {
		return nil, fmt.Errorf("Cron 日期字段无效 (%s): %w", fields[2], err)
	}
	if err := parseCronField(fields[3], 1, 12, false, s.month[:]); err != nil {
		return nil, fmt.Errorf("Cron 月份字段无效 (%s): %w", fields[3], err)
	}
	if err := parseCronField(fields[4], 0, 7, true, s.dow[:]); err != nil {
		return nil, fmt.Errorf("Cron 星期字段无效 (%s): %w", fields[4], err)
	}

	return s, nil
}

func parseCronField(field string, minVal, maxVal int, wrapSunday bool, dst []bool) error {
	parts := strings.Split(field, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("存在空片段")
		}

		step := 1
		rangePart := part
		if strings.Contains(part, "/") {
			segs := strings.Split(part, "/")
			if len(segs) != 2 || segs[0] == "" || segs[1] == "" {
				return fmt.Errorf("步长语法错误: %s", part)
			}
			rangePart = segs[0]
			n, err := strconv.Atoi(segs[1])
			if err != nil || n <= 0 {
				return fmt.Errorf("步长必须为正整数: %s", segs[1])
			}
			step = n
		}

		var start, end int
		switch {
		case rangePart == "*":
			start = minVal
			end = maxVal
			if wrapSunday {
				end = 6
			}
		case strings.Contains(rangePart, "-"):
			bounds := strings.Split(rangePart, "-")
			if len(bounds) != 2 {
				return fmt.Errorf("区间语法错误: %s", rangePart)
			}
			a, err1 := strconv.Atoi(bounds[0])
			b, err2 := strconv.Atoi(bounds[1])
			if err1 != nil || err2 != nil {
				return fmt.Errorf("区间边界必须为整数: %s", rangePart)
			}
			if a < minVal || b > maxVal || a > b {
				return fmt.Errorf("区间越界 (%d..%d): %s", minVal, maxVal, rangePart)
			}
			start, end = a, b
		default:
			v, err := strconv.Atoi(rangePart)
			if err != nil {
				return fmt.Errorf("数值无效: %s", rangePart)
			}
			if v < minVal || v > maxVal {
				return fmt.Errorf("数值越界 (%d..%d): %d", minVal, maxVal, v)
			}
			if strings.Contains(part, "/") {
				start = v
				end = maxVal
				if wrapSunday {
					end = 6
				}
			} else {
				start, end = v, v
			}
		}

		for v := start; v <= end; v += step {
			idx := v
			if wrapSunday && idx == 7 {
				idx = 0
			}
			if idx >= 0 && idx < len(dst) {
				dst[idx] = true
			}
		}
	}
	return nil
}

// Matches 判断给定时刻（按分钟粒度）是否匹配 Cron 规则。
func (s *CronSchedule) Matches(t time.Time) bool {
	if s == nil {
		return false
	}
	if !s.minute[t.Minute()] || !s.hour[t.Hour()] || !s.month[int(t.Month())] {
		return false
	}
	domMatch := s.dom[t.Day()]
	dowMatch := s.dow[int(t.Weekday())]

	// 标准 Vixie Cron 语义：若日期和星期同时显式限定，满足其一即可；否则取限定项。
	if !s.domWildcard && !s.dowWildcard {
		return domMatch || dowMatch
	}
	if !s.domWildcard {
		return domMatch
	}
	if !s.dowWildcard {
		return dowMatch
	}
	return true
}

// NextAfter 返回严格晚于 t 的下一次触发时间；若 1 年内无匹配则返回零值时间。
func (s *CronSchedule) NextAfter(t time.Time) time.Time {
	if s == nil {
		return time.Time{}
	}
	cur := t.Truncate(time.Minute).Add(time.Minute)
	const maxMinutes = 366 * 24 * 60
	for i := 0; i < maxMinutes; i++ {
		if s.Matches(cur) {
			return cur
		}
		cur = cur.Add(time.Minute)
	}
	return time.Time{}
}
