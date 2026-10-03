package model

import (
	"reflect"
	"testing"
)

func TestParseNATPortRange(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		expected  []int
		expectErr bool
	}{
		{
			name:      "single port",
			raw:       "8443",
			expected:  []int{8443},
			expectErr: false,
		},
		{
			name:      "simple range",
			raw:       "10000-10003",
			expected:  []int{10000, 10001, 10002, 10003},
			expectErr: false,
		},
		{
			name:      "multiple segments and ranges",
			raw:       "10000-10002, 10005, 10008-10009",
			expected:  []int{10000, 10001, 10002, 10005, 10008, 10009},
			expectErr: false,
		},
		{
			name:      "deduplication and sorting",
			raw:       "10005, 10001-10003, 10002",
			expected:  []int{10001, 10002, 10003, 10005},
			expectErr: false,
		},
		{
			name:      "empty string",
			raw:       "   ",
			expectErr: true,
		},
		{
			name:      "invalid characters",
			raw:       "abc-def",
			expectErr: true,
		},
		{
			name:      "reversed range",
			raw:       "2000-1000",
			expectErr: true,
		},
		{
			name:      "out of bounds high",
			raw:       "70000",
			expectErr: true,
		},
		{
			name:      "out of bounds zero",
			raw:       "0-10",
			expectErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := ParseNATPortRange(tt.raw)
			if (err != nil) != tt.expectErr {
				t.Fatalf("expected error: %v, got: %v", tt.expectErr, err)
			}
			if !tt.expectErr {
				if !reflect.DeepEqual(res, tt.expected) {
					t.Errorf("expected %v, got %v", tt.expected, res)
				}
			}
		})
	}
}

func TestIsPortAllowed(t *testing.T) {
	portRange := "10000-10005, 20000"
	if !IsPortAllowed(10000, portRange) {
		t.Errorf("10000 should be allowed")
	}
	if !IsPortAllowed(10003, portRange) {
		t.Errorf("10003 should be allowed")
	}
	if !IsPortAllowed(20000, portRange) {
		t.Errorf("20000 should be allowed")
	}
	if IsPortAllowed(10006, portRange) {
		t.Errorf("10006 should not be allowed")
	}
	if IsPortAllowed(80, portRange) {
		t.Errorf("80 should not be allowed")
	}
}
