//go:build windows

package pluginhost

import "os"

func makeCallbackSocketPair() (parent, child *os.File, err error) {
	return nil, nil, nil
}
