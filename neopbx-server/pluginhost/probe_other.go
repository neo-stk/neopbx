//go:build (!linux || (linux && !amd64 && !arm64)) && pluginhost_probe

package pluginhost

func runSandboxProbe(_ SandboxProbeRequest) SandboxProbeResult {
	return SandboxProbeResult{}
}
