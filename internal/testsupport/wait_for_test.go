package testsupport

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

type deadlineProbe struct{ left time.Duration }

func (p *deadlineProbe) WaitUntilReady(ctx context.Context, _ wait.StrategyTarget) error {
	if deadline, ok := ctx.Deadline(); ok {
		p.left = time.Until(deadline)
	}

	return nil
}

func TestWaitFor_SlowContainer_GetsWholeStartupTimeout(t *testing.T) {
	t.Parallel()
	probe := &deadlineProbe{}
	var request testcontainers.GenericContainerRequest
	if err := waitFor(probe)(&request); err != nil {
		t.Fatalf("applying the option: %v", err)
	}

	err := request.WaitingFor.WaitUntilReady(t.Context(), nil)

	if err != nil {
		t.Fatalf("waiting: %v", err)
	}
	if probe.left < startupTimeout-time.Second {
		t.Errorf("time left to start = %v, want %v", probe.left, startupTimeout)
	}
}
