package format

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Money formats a float with two decimal places and thousands separators (e.g. 1,234,567.89).
func Money(f float64) string {
	neg := f < 0
	if neg {
		f = -f
	}
	cents := int64(math.Round(f*100 + 1e-9))
	whole := cents / 100
	frac := cents % 100
	s := intWithCommas(whole) + fmt.Sprintf(".%02d", frac)
	if neg {
		return "-" + s
	}
	return s
}

func intWithCommas(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	first := len(s) % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(s[:first])
	for i := first; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// PlainAmountForInput formats a float as a plain decimal string (no scientific notation, no thousands separators).
func PlainAmountForInput(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}
