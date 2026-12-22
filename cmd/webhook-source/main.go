// Command webhook-source submits one immutable, already spooled webhook event.
package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nixys/nxs-anomaly/internal/webhooksource"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: webhook-source RELATIVE_EVENT_PATH")
	}
	endpoint := os.Getenv("NXS_ANOMALY_WEBHOOK_URL")
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("set NXS_ANOMALY_WEBHOOK_URL to an HTTPS ingest URL")
	}
	raw, err := readEvent(os.Args[1])
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if _, err := webhooksource.Send(ctx, &http.Client{Timeout: 30 * time.Second}, endpoint, raw); err != nil {
		return err
	}
	return nil
}

func readEvent(name string) ([]byte, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(name)
}
