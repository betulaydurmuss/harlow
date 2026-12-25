package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/demo"
	"github.com/betulaydurmuss/harlow/internal/logging"
	"github.com/betulaydurmuss/harlow/internal/server"
	"github.com/betulaydurmuss/harlow/internal/store"
)

func init() {
	register(command{"serve", "explore recordings in the browser", serveCmd})
	register(command{"demo", "write the demo recordings to a folder", demoCmd})
}

// demoFiles are the demo recordings by name.
var demoFiles = []struct {
	name  string
	write func(io.Writer) error
}{{"shop-before.har", demo.WriteBefore}, {"shop-after.har", demo.WriteAfter}}

func serveCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("serve", stderr, "[file.har...]")
	addr := fs.String("addr", "127.0.0.1:8772", "panel listen address")
	listenAny := fs.Bool("listen-any", false, "permit a panel address other than loopback")
	token := fs.String("token", os.Getenv("HARLOW_TOKEN"), "API token (default $HARLOW_TOKEN)")
	demoMode := fs.Bool("demo", false, "open the built-in demo recordings")
	budgetFile := fs.String("budget", "", "budget file with the site's hosts and limits (with -demo, the demo budget by default)")
	noBudget := fs.Bool("no-budget", false, "work without a budget, even with -demo")
	maxUpload := fs.Int64("max-upload", 256<<20, "largest file the panel may upload, in bytes (0 turns uploads off)")
	logFormat := fs.String("log-format", "text", "log format: text or json")
	logLevel := fs.String("log-level", "info", "log level")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := checkListen(*addr, *listenAny); err != nil {
		return err
	}
	if *listenAny && *token == "" {
		return errors.New("-listen-any needs -token (or $HARLOW_TOKEN): a recording shows what somebody looked at")
	}
	if *noBudget && *budgetFile != "" {
		return errors.New("-budget and -no-budget contradict each other")
	}
	log, err := logging.New(stderr, *logFormat, *logLevel)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	bud, err := loadBudget(*budgetFile)
	if err != nil {
		return err
	}
	if bud == nil && *demoMode && !*noBudget {
		if bud, err = budget.Load(strings.NewReader(demo.Budget), "demo.budget"); err != nil {
			return err
		}
	}
	set := store.NewSet(bud)
	mode := "files"
	if *demoMode {
		mode = "demo"
		for _, d := range demoFiles {
			var buf bytes.Buffer
			if err := d.write(&buf); err != nil {
				return err
			}
			if _, err := set.Add(&buf, d.name, "built-in demo"); err != nil {
				return err
			}
		}
	}
	names, err := expand(fs.Args())
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, err := readFile(set, name, nil); err != nil {
			return err
		}
	}

	srv := &http.Server{
		Handler: server.New(server.Options{
			Set: set, Log: log, Token: *token, MaxUpload: *maxUpload,
			Meta: server.Meta{Version: version, Started: time.Now().UTC(), Mode: mode},
		}),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	link := panelURL(ln.Addr().String(), *token)
	budName := "none"
	if bud != nil {
		budName = bud.Source
	}
	log.Info("panel", "url", link, "recordings", len(set.Infos()), "mode", mode, "budget", budName)
	fmt.Fprintf(stdout, "panel: %s\n", link)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err = <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func demoCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("demo", stderr, "")
	dir := fs.String("dir", ".", "folder to write to")
	if err := parse(fs, args, 0); err != nil {
		return err
	}
	files := map[string][]byte{"shop.budget": []byte(demo.Budget)}
	names := []string{}
	for _, d := range demoFiles {
		var buf bytes.Buffer
		if err := d.write(&buf); err != nil {
			return err
		}
		files[d.name] = buf.Bytes()
		names = append(names, d.name)
	}
	for _, name := range append(names, "shop.budget") {
		path := filepath.Join(*dir, name)
		if err := os.WriteFile(path, files[name], 0o600); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(stdout, "wrote", path); err != nil {
			return err
		}
	}
	return nil
}

// checkListen refuses an address outside loopback unless allowed.
func checkListen(addr string, anyAddr bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address %q: %w", addr, err)
	}
	if anyAddr || strings.EqualFold(host, "localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing to listen on %q: use a loopback address or pass -listen-any", addr)
}

func panelURL(addr, token string) string {
	u := url.URL{Scheme: "http", Host: addr, Path: "/"}
	if token != "" {
		u.RawQuery = url.Values{"token": {token}}.Encode()
	}
	return u.String()
}
