package main

import (
	"context"
	"errors"
)

func startTCP(context.Context, string) (func(), error) {
	return nil, errors.New("TCP redirection requires Linux")
}

func clearTCP() {}

func startTailscale(context.Context, string) (*tailscaleRelay, error) {
	return nil, errors.New("Tailscale redirection requires Linux")
}

func clearTailscale() {}
