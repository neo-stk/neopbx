package store

import (
	"strconv"
	"strings"
)

// AmongSQL is the condition that column is one of ids. The ids are written
// into the text: a flood's are more than a statement takes parameters.
func AmongSQL(column string, ids []int64) string {
	if len(ids) == 0 {
		return "1 = 0"
	}
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = strconv.FormatInt(id, 10)
	}
	return column + " IN (" + strings.Join(list, ",") + ")"
}
