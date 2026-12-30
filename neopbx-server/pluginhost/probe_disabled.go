//go:build !pluginhost_probe

package pluginhost

import "net/http"

// registerSandboxProbeRoute is a no-op in shipped binaries.
func registerSandboxProbeRoute(_ *http.ServeMux) {}
