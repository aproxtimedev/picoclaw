package agent

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestScheduleGatewayRestart_RefusedOutsideGateway(t *testing.T) {
	gatewayProcess.Store(false)
	if _, err := scheduleGatewayRestart(); err == nil {
		t.Fatal("expected refusal when not running as gateway")
	} else if !strings.Contains(err.Error(), "gateway") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestScheduleGatewayRestart_SchedulesExec(t *testing.T) {
	gatewayProcess.Store(true)
	defer gatewayProcess.Store(false)

	oldDelay, oldExec := restartDelay, execSelfFn
	defer func() { restartDelay, execSelfFn = oldDelay, oldExec }()
	restartDelay = 10 * time.Millisecond

	var called atomic.Bool
	execSelfFn = func() error {
		called.Store(true)
		return nil
	}

	msg, err := scheduleGatewayRestart()
	if err != nil {
		t.Fatalf("scheduleGatewayRestart: %v", err)
	}
	if !strings.Contains(msg, "direstart") {
		t.Fatalf("unexpected message: %q", msg)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if called.Load() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("execSelfFn was not called after the restart delay")
}
