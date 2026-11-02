package subscriber

import (
	"regexp"
	"strings"
)

var multiSpaceRegex = regexp.MustCompile(`[ \t\xA0]+`)

// IsEmoji reports whether r is an Emoji character, symbol, or modifier.
func IsEmoji(r rune) bool {
	// Regional indicator symbols (flags: 1F1E6 - 1F1FF)
	if r >= 0x1F1E6 && r <= 0x1F1FF {
		return true
	}
	// Emoticons (1F600 - 1F64F)
	if r >= 0x1F600 && r <= 0x1F64F {
		return true
	}
	// Miscellaneous Symbols and Pictographs (1F300 - 1F5FF)
	if r >= 0x1F300 && r <= 0x1F5FF {
		return true
	}
	// Transport and Map Symbols (1F680 - 1F6FF)
	if r >= 0x1F680 && r <= 0x1F6FF {
		return true
	}
	// Supplemental Symbols and Pictographs (1F900 - 1F9FF)
	if r >= 0x1F900 && r <= 0x1F9FF {
		return true
	}
	// Symbols and Pictographs Extended-A (1FA70 - 1FAFF)
	if r >= 0x1FA70 && r <= 0x1FAFF {
		return true
	}
	// Miscellaneous Symbols (2600 - 26FF)
	if r >= 0x2600 && r <= 0x26FF {
		return true
	}
	// Dingbats (2700 - 27BF)
	if r >= 0x2700 && r <= 0x27BF {
		return true
	}
	// Miscellaneous Symbols and Arrows / Stars / Circles (2B50, 2B55, etc)
	if r >= 0x2B50 && r <= 0x2B55 {
		return true
	}
	// Geometric Shapes Extended (1F780 - 1F7FF)
	if r >= 0x1F780 && r <= 0x1F7FF {
		return true
	}
	// Mahjong / Domino / Playing Cards (1F000 - 1F0FF)
	if r >= 0x1F000 && r <= 0x1F0FF {
		return true
	}
	// Technical symbols commonly used as emoji:
	// Watch (231A), Hourglass (231B), Media buttons (23E9-23EC, 23F0-23F3, 23F8-23FA)
	if (r >= 0x231A && r <= 0x231B) ||
		(r >= 0x23E9 && r <= 0x23EC) ||
		(r >= 0x23F0 && r <= 0x23F3) ||
		(r >= 0x23F8 && r <= 0x23FA) {
		return true
	}
	// Combining Enclosing Keycap (20E3)
	if r == 0x20E3 {
		return true
	}
	// Variation Selectors (FE00 - FE0F)
	if r >= 0xFE00 && r <= 0xFE0F {
		return true
	}
	// Zero-Width Joiner (200D)
	if r == 0x200D {
		return true
	}
	// Skin Tone Modifiers (1F3FB - 1F3FF)
	if r >= 0x1F3FB && r <= 0x1F3FF {
		return true
	}
	return false
}

// StripEmoji removes all emoji runes, collapses multiple spaces, and trims ends.
// If stripping results in an empty string (e.g. node name was purely emojis),
// the original string is returned to prevent producing an unnamed node.
func StripEmoji(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !IsEmoji(r) {
			b.WriteRune(r)
		}
	}
	cleaned := b.String()
	cleaned = multiSpaceRegex.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return s
	}
	return cleaned
}
