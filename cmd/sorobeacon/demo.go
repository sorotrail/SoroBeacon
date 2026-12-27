package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/sorotrail/sorobeacon/internal/apiclient"
	"github.com/sorotrail/sorobeacon/internal/notify"
)

const (
	// demoContract is the native XLM asset contract on testnet. It is watched
	// because it is busy enough to raise alerts within seconds.
	demoContract = "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC"
	demoAddr     = "127.0.0.1:8080"
	// demoRule alerts on transfers of at least 100 XLM (7 decimals).
	demoRule = `{"event_name":"transfer","comparison":"gte","threshold":"1000000000"}`
)

// runDemo runs the real service against testnet with nothing to configure:
// a temporary SQLite database, and a local webhook receiver that prints each
// alert it is sent. Variables already set in the environment win, except
// DATABASE_URL, so a demo never writes to a real deployment's database.
func runDemo(out io.Writer) error {
	dir, err := os.MkdirTemp("", "sorobeacon-demo-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	if err := os.Setenv("DATABASE_URL", "sqlite://"+filepath.ToSlash(filepath.Join(dir, "demo.db"))); err != nil {
		return err
	}
	for k, v := range map[string]string{"NETWORK": "testnet", "HTTP_ADDR": demoAddr, "LOG_LEVEL": "error"} {
		if _, set := os.LookupEnv(k); !set {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("demo: starting webhook receiver: %w", err)
	}
	receiver := &http.Server{Handler: demoReceiver(out), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = receiver.Serve(ln) }()
	defer func() { _ = receiver.Close() }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	base := "http://" + os.Getenv("HTTP_ADDR")
	go func() {
		if err := setUpDemo(ctx, base, "http://"+ln.Addr().String()); err != nil {
			if !errors.Is(err, context.Canceled) {
				_, _ = fmt.Fprintln(out, "demo setup failed:", err)
			}
			return
		}
		_, _ = fmt.Fprintf(out, "SoroBeacon demo: watching native XLM on Stellar testnet for transfers of 100 XLM or more.\n"+
			"Dashboard: %s\nAlerts delivered to a local webhook appear below. Press Ctrl+C to stop.\n\n", base)
	}()
	return run()
}

// setUpDemo waits for the service, then creates a channel, a monitor and a
// rule through the same HTTP API an operator would use.
func setUpDemo(ctx context.Context, base, webhookURL string) error {
	c := apiclient.New(base, apiclient.WithToken(os.Getenv("API_TOKEN")))
	if err := waitForDemo(ctx, c); err != nil {
		return err
	}
	config, err := json.Marshal(map[string]string{"url": webhookURL, "secret": "demo-signing-secret"})
	if err != nil {
		return err
	}
	ch, err := c.CreateChannel(ctx, apiclient.ChannelCreate{Name: "demo webhook", Type: "webhook", Config: config})
	if err != nil {
		return fmt.Errorf("creating channel: %w", err)
	}
	m, err := c.CreateMonitor(ctx, apiclient.MonitorCreate{
		Name: "Large XLM transfers", ContractIDs: []string{demoContract}, ChannelIDs: []int64{ch.ID},
	})
	if err != nil {
		return fmt.Errorf("creating monitor: %w", err)
	}
	if _, err := c.CreateRule(ctx, m.ID, apiclient.RuleCreate{Type: "value_threshold", Params: json.RawMessage(demoRule)}); err != nil {
		return fmt.Errorf("creating rule: %w", err)
	}
	return nil
}

// waitForDemo polls the API until it answers or 30 seconds pass.
func waitForDemo(ctx context.Context, c *apiclient.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		_, err := c.ListMonitors(ctx, apiclient.ListOptions{})
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("service did not become ready: %w", err)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// demoReceiver is the webhook endpoint: it prints every alert delivered to it.
func demoReceiver(out io.Writer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var a notify.Alert
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&a); err != nil {
			http.Error(w, "invalid alert", http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintln(out, formatDemoAlert(a))
	})
}

// formatDemoAlert renders one alert as a line with an explorer link, so the
// transfer behind it can be checked independently.
func formatDemoAlert(a notify.Alert) string {
	var payload struct {
		Value json.Number `json:"value"`
	}
	amount := "?"
	if err := json.Unmarshal(a.Payload, &payload); err == nil {
		if stroops, ok := new(big.Rat).SetString(payload.Value.String()); ok {
			amount = new(big.Rat).Quo(stroops, big.NewRat(10_000_000, 1)).FloatString(2)
		}
	}
	return fmt.Sprintf("ALERT  %s  %s XLM  ledger %d  https://stellar.expert/explorer/testnet/tx/%s",
		a.EventName, amount, a.Ledger, a.TxHash)
}
