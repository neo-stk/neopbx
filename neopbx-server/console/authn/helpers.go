package authn

import (
	"database/sql/driver"
	"strconv"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

func strconvFormat(n int64) string { return strconv.FormatInt(n, 10) }

func storeTime(t time.Time) driver.Valuer { return store.TimeValue(t) }
