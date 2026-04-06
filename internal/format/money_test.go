package format

import "testing"

func TestMoney(t *testing.T) {
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0.00"},
		{1.2, "1.20"},
		{1234.5, "1,234.50"},
		{1234567.89, "1,234,567.89"},
		{-999.01, "-999.01"},
	}
	for _, tc := range tests {
		if got := Money(tc.in); got != tc.want {
			t.Errorf("Money(%v) = %q want %q", tc.in, got, tc.want)
		}
	}
}

func TestPlainAmountForInput(t *testing.T) {
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{1.5, "1.5"},
		{1_000_000, "1000000"},
		{1234567.89, "1234567.89"},
	}
	for _, tc := range tests {
		if got := PlainAmountForInput(tc.in); got != tc.want {
			t.Errorf("PlainAmountForInput(%v) = %q want %q", tc.in, got, tc.want)
		}
	}
}
