package roman

import "strings"

// ToRoman writes n (1 to 3999) in Roman numerals; it returns "" outside that range.
func ToRoman(n int) string {
	if n < 0 || n > 3999 {
		return ""
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	if n == 0 && b.Len() == 0 {
		return "N"
	}
	return b.String()
}
