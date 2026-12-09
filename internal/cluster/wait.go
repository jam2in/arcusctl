package cluster

import (
	"fmt"
	"time"
)

const (
	pollInterval           = 2 * time.Second
	processExitTimeout     = 30 * time.Second
	nodeReadyTimeout       = 60 * time.Second
	replicationSyncTimeout = 10 * time.Minute
	switchoverTimeout      = 60 * time.Second
)

func waitUntil(
	description string,
	timeout time.Duration,
	check func() (unmetReason string, err error),
) error {
	fmt.Printf("  waiting for %s (up to %s)...\n", description, timeout)

	deadline := time.Now().Add(timeout)
	for {
		unmetReason, err := check()
		if err != nil {
			return err
		}
		if unmetReason == "" {
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for %s (%s)", timeout, description, unmetReason)
		}
		time.Sleep(pollInterval)
	}
}
