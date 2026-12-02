//go:build !linux && !darwin && !windows

package presence

import "context"

func detectOS(_ context.Context) (Status, error) {
	return Status{Source: "unsupported"}, nil
}
