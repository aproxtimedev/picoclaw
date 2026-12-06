package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// gatewayProcess marks whether this process is the long-running
// gateway (set by pkg/gateway at startup). /restart only makes sense
// there: in a one-shot CLI invocation re-executing would just rerun
// the CLI command instead of restarting a service.
var gatewayProcess atomic.Bool

// MarkGatewayProcess records that this process is the gateway. Called
// once by pkg/gateway.Run before the agent loop starts.
func MarkGatewayProcess() {
	gatewayProcess.Store(true)
}

// IsGatewayProcess reports whether this process is the gateway.
func IsGatewayProcess() bool {
	return gatewayProcess.Load()
}

// restartDelay gives the /restart reply time to flush through the
// outbound pipeline before the process image is replaced.
var restartDelay = 2 * time.Second

// execSelfFn replaces the current process image with a fresh copy of
// the same binary and arguments. It only returns on failure. A
// variable so tests can stub it.
var execSelfFn = func() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	argv := append([]string{exe}, os.Args[1:]...)
	return syscall.Exec(exe, argv, os.Environ())
}

// restartMarker is left on disk right before the re-exec so the new
// process knows a restart was requested (and where to announce its
// return). Without it, the user only sees the "restarting…" message
// and has no confirmation the gateway actually came back.
type restartMarker struct {
	Channel string `json:"channel"`
	ChatID  string `json:"chat_id"`
	At      int64  `json:"at"` // unix seconds
}

func restartMarkerPath() string {
	return filepath.Join(config.GetHome(), "restart-pending.json")
}

func writeRestartMarker(channel, chatID string) {
	if channel == "" || chatID == "" {
		return
	}
	data, err := json.Marshal(restartMarker{Channel: channel, ChatID: chatID, At: time.Now().Unix()})
	if err != nil {
		return
	}
	// Best effort: a failed marker only costs the success
	// notification, never the restart itself.
	_ = os.WriteFile(restartMarkerPath(), data, 0o600)
}

// restartNotifyWindow bounds how old a marker may be to still count
// as "the restart that just happened".
const restartNotifyWindow = 10 * time.Minute

// ConsumeRestartNotification is called by the gateway once its
// channels are up. If a fresh restart marker exists, it publishes a
// "back online" message to the chat that requested the restart. The
// marker is removed either way, so the notification fires at most
// once and stale markers never linger.
func ConsumeRestartNotification(ctx context.Context, publish func(context.Context, bus.OutboundMessage) error) {
	path := restartMarkerPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = os.Remove(path)

	var marker restartMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		return
	}
	if marker.Channel == "" || marker.ChatID == "" {
		return
	}
	downtime := time.Since(time.Unix(marker.At, 0))
	if downtime < 0 || downtime > restartNotifyWindow {
		return
	}
	msg := bus.OutboundMessage{
		Channel: marker.Channel,
		ChatID:  marker.ChatID,
		Content: fmt.Sprintf("✅ Restart berhasil — Michelle online lagi (offline ±%d detik).", int(downtime.Seconds())),
	}
	if err := publish(ctx, msg); err != nil {
		logger.Error(fmt.Sprintf("Failed to send restart success notification: %v", err))
	}
}

// scheduleGatewayRestart queues an in-place restart of the gateway
// process and returns the user-facing confirmation. The exec happens
// after restartDelay so the confirmation reply can be delivered
// first. Sessions and config are reloaded from disk by the new
// process, exactly like a manual restart. A marker is left behind so
// the new process can announce it is back (see
// ConsumeRestartNotification).
func scheduleGatewayRestart(channel, chatID string) (string, error) {
	if !IsGatewayProcess() {
		return "", fmt.Errorf("/restart cuma bisa dipakai pas PicoClaw jalan sebagai gateway — dari CLI one-shot nggak bisa (dan nggak ada yang perlu direstart di sana).")
	}
	writeRestartMarker(channel, chatID)
	go func() {
		time.Sleep(restartDelay)
		logger.Info("Restarting gateway process in place via /restart (re-exec self)")
		if err := execSelfFn(); err != nil {
			logger.Error(fmt.Sprintf("Gateway re-exec failed, process keeps running: %v", err))
		}
	}()
	return "Gateway direstart — prosesnya diganti baru di tempat (binary + config dibaca ulang dari disk). Aku kabarin lagi di sini begitu online kembali; sesi dan riwayat aman karena tersimpan di disk.", nil
}
