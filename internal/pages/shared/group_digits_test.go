package shared

import "testing"

func TestGroupDigits(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"", ""},
		{"1", "1"},
		{"12", "12"},
		{"123", "123"},
		{"1234", "1,234"},
		{"1234567", "1,234,567"},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			if got := GroupDigits(tc.in); got != tc.want {
				t.Fatalf("GroupDigits(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
