//go:build !linux

package backend

import (
	"errors"
	"time"
)

func NewResidentLlama(_ string, _ time.Duration) (TextWorker, func(), error) {
	return nil, nil, errors.New("the resident llama-server worker currently requires Linux")
}
