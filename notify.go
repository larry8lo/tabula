package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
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
