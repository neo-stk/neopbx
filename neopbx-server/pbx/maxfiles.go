package pbx

// maxFiles is how many files Asterisk may have open: want, or the server's own hard limit
// when that is lower. The two run on one machine with the same default, as containers do,
// and Asterisk stays at its soft limit, often 1024, when it asks for more than it may
// have. 0 as the limit is not known.
func maxFiles(want int, limit uint64) int {
	if limit > 0 && limit < uint64(want) {
		return int(limit)
	}
	return want
}
