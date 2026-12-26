// Command artex-oob runs a standalone ARTEX out-of-band node. It owns public
// protocol listeners and a local encrypted spool, and exposes an admin API the
// ARTEX panel polls. It never calls the panel.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Autumn-27/artex/oobnode"
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "init" {
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		token := hex.EncodeToString(b)
		fmt.Printf("ARTEX_OOB_TOKEN=%s\n", token)
		fmt.Println("Start the node with: ARTEX_OOB_TOKEN=<token> artex-oob serve")
		return
	}
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("artex-oob", flag.ExitOnError)
	addr := fs.String("admin-addr", envOr("ARTEX_OOB_ADMIN_ADDR", "127.0.0.1:8787"), "admin API listen address")
	token := fs.String("token", envOr("ARTEX_OOB_TOKEN", ""), "admin API bearer token (required)")
	dataDir := fs.String("data-dir", envOr("ARTEX_OOB_DATA_DIR", "oob-node-data"), "spool/transcript data directory")
	keyFile := fs.String("key-file", envOr("ARTEX_OOB_KEY_FILE", ""), "node sealing key file (default <data-dir>/node.key)")
	baseDomain := fs.String("base-domain", envOr("ARTEX_OOB_BASE_DOMAIN", ""), "informational base OOB domain")
	publicHost := fs.String("public-host", envOr("ARTEX_OOB_PUBLIC_HOST", ""), "public IPv4 used in DNS A answers (default 127.0.0.1)")
	_ = fs.Parse(args)
	if *token == "" {
		log.Fatalf("ARTEX_OOB_TOKEN is required (run `artex-oob init` to generate one)")
	}
	n, err := oobnode.NewNode(oobnode.Config{
		AdminAddr: *addr, Token: *token, DataDir: *dataDir, KeyFile: *keyFile,
		BaseDomain: *baseDomain, PublicHost: *publicHost,
	})
	if err != nil {
		log.Fatalf("init oob node: %v", err)
	}
	defer n.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("[artex-oob] admin API on http://%s, data dir %s", *addr, *dataDir)
	done := make(chan error, 1)
	go func() { done <- n.Run(ctx) }()
	select {
	case <-ctx.Done():
		time.Sleep(200 * time.Millisecond)
	case err := <-done:
		if err != nil {
			log.Fatalf("oob node: %v", err)
		}
	}
}
