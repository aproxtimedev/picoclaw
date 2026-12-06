package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
)

func TestScheduleGatewayRestart_RefusedOutsideGateway(t *testing.T) {
	gatewayProcess.Store(false)
	if _, err := scheduleGatewayRestart("telegram", "123"); err == nil {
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

	msg, err := scheduleGatewayRestart("", "")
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

func writeMarkerFile(t *testing.T, marker restartMarker) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)
	data, err := json.Marshal(marker)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "restart-pending.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConsumeRestartNotification_FreshMarkerPublishesOnce(t *testing.T) {
	path := writeMarkerFile(t, restartMarker{Channel: "telegram", ChatID: "123", At: time.Now().Unix()})

	var published []bus.OutboundMessage
	publish := func(_ context.Context, msg bus.OutboundMessage) error {
		published = append(published, msg)
		return nil
	}
	ConsumeRestartNotification(context.Background(), publish)

	if len(published) != 1 {
		t.Fatalf("published %d messages, want 1", len(published))
	}
	if published[0].Channel != "telegram" || published[0].ChatID != "123" {
		t.Fatalf("wrong target: %+v", published[0])
	}
	if !strings.Contains(published[0].Content, "Restart berhasil") {
		t.Fatalf("unexpected content: %q", published[0].Content)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("marker file should be removed after consumption")
	}

	// Second call: marker gone, nothing more is published.
	ConsumeRestartNotification(context.Background(), publish)
	if len(published) != 1 {
		t.Fatalf("published %d messages after second consume, want 1", len(published))
	}
}

func TestConsumeRestartNotification_StaleMarkerIgnored(t *testing.T) {
	path := writeMarkerFile(t, restartMarker{
		Channel: "telegram",
		ChatID:  "123",
		At:      time.Now().Add(-time.Hour).Unix(),
	})

	called := false
	ConsumeRestartNotification(context.Background(), func(_ context.Context, _ bus.OutboundMessage) error {
		called = true
		return nil
	})
	if called {
		t.Fatal("stale marker must not trigger a notification")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("stale marker should still be removed")
	}
}
