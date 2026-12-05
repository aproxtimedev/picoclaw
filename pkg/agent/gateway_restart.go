package agent

import (
	"fmt"
	"os"
	"sync/atomic"
	"syscall"
	"time"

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

// scheduleGatewayRestart queues an in-place restart of the gateway
// process and returns the user-facing confirmation. The exec happens
// after restartDelay so the confirmation reply can be delivered
// first. Sessions and config are reloaded from disk by the new
// process, exactly like a manual restart.
func scheduleGatewayRestart() (string, error) {
	if !IsGatewayProcess() {
		return "", fmt.Errorf("/restart cuma bisa dipakai pas PicoClaw jalan sebagai gateway — dari CLI one-shot nggak bisa (dan nggak ada yang perlu direstart di sana).")
	}
	go func() {
		time.Sleep(restartDelay)
		logger.Info("Restarting gateway process in place via /restart (re-exec self)")
		if err := execSelfFn(); err != nil {
			logger.Error(fmt.Sprintf("Gateway re-exec failed, process keeps running: %v", err))
		}
	}()
	return "Gateway direstart — prosesnya diganti baru di tempat (binary + config dibaca ulang dari disk). Bot balik online dalam beberapa detik; sesi dan riwayat aman karena tersimpan di disk.", nil
}
