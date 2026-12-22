//go:build contract

package contract_test

import (
	"os"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

func TestMain(m *testing.M) { os.Exit(contract.Main(m)) }

// TestMatrix sends one placeholder request per route for every role.
func TestMatrix(t *testing.T) { contract.RunMatrix(t) }

// TestCases runs the hand-written cases of the cases_*_test.go files.
func TestCases(t *testing.T) { contract.RunCases(t) }

// TestSockets opens the console's websocket as every role. It stands after
// TestCases, whose goldens expect the server as the seed left it.
func TestSockets(t *testing.T) { contract.RunSockets(t) }

// TestLimits meets the rate limits of a server with low ones.
func TestLimits(t *testing.T) { contract.RunLimits(t) }

// TestEveryRouteIsCovered fails when a route of openapi.json has no case
// and no reason in caseExclusions. It needs no server.
func TestEveryRouteIsCovered(t *testing.T) { contract.CheckCoverage(t) }
