package main

import (
	"context"
	"errors"
)

func startTCP(context.Context, string) (func(), error) {
	return nil, errors.New("TCP redirection requires Linux")
}

func clearTCP() {}
