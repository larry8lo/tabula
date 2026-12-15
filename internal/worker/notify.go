package worker

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"time"
)

const notifyScript = `on run argv
  display notification (item 2 of argv) with title (item 1 of argv)
end run`

// osascriptNotify shows a macOS notification.
func osascriptNotify(ctx context.Context, title, message string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", notifyScript, "--", title, message).CombinedOutput()
	if err != nil {
		return fmt.Errorf("osascript: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// DesktopNotifier returns a Notifier that shows notifications on macOS, or logs them on other platforms.
func DesktopNotifier(logger *slog.Logger) Notifier {
	if runtime.GOOS != "darwin" {
		return func(ctx context.Context, title, message string) error {
			logger.Info("notification skipped (not macOS)", "title", title, "message", message)
			return nil
		}
	}
	return osascriptNotify
}
