package numbering

// Mask writes a number with only its last three digits: "...010". Other
// text comes back as "...". Logs of the real network test and notices
// that must not carry a caller's or sender's number use it.
func Mask(n string) string {
	var digits []rune
	for _, r := range n {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	if len(digits) <= 3 {
		return "..." + string(digits)
	}
	return "..." + string(digits[len(digits)-3:])
}
