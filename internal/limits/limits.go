// Package limits makes the operating system enforce CPU and memory limits.
//
//	systemd service   systemctl set-property   (Linux)
//	container         docker/podman update     (Linux)
//	other process     own control group        (Linux)
//	anything          Job Object               (Windows)
//
// No operating system can cap one program's share of a GPU, so GPU limits are
// watched by the monitor package instead.
package limits

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func run(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return errors.New(msg)
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// slug makes a short, safe, stable name for an app ID.
func slug(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:8])
}
