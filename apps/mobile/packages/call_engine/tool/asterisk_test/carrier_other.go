//go:build !linux

package main

import (
	"context"
	"errors"
	"net/http"
)

// The carrier simulator runs in Docker on Linux only (carrier_steps.go).
type carrierRig struct{}

func (*carrierRig) close() {}

func startCarrier(context.Context, *adminClient, string) (*carrierRig, error) {
	return nil, errors.New("the carrier simulator runs on Linux only")
}

func (c *controlServer) addCarrierSteps(*http.ServeMux) {}
