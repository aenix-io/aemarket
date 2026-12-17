// Command aemarket-browser is the browser worker of aemarket's Content
// section: it takes the browser jobs from aemarket's queue and runs them in
// a Chromium with a persistent profile per account — Habr up to the
// publication settings, Medium's import, LinkedIn articles, OpenNet's news
// form up to the send button, and the owner's one-time login — posting a
// screenshot of every step. It runs next to Xvfb and noVNC, which aemarket
// shows to admins as the browser view. Design: docs/design/content.md,
// "Connectors"; deployment: deploy/content-browser.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const usage = `Usage: aemarket-browser [flags]

Environment:
  AEMARKET_URL             aemarket's address as the worker reaches it, e.g. http://aemarket:8790
  AEMARKET_BROWSER_TOKEN   the worker's token; aemarket must have the same one
  DISPLAY                  the X display the browsers show on (the browser view), e.g. :99

Flags:
`

type config struct {
	URL, Token, Profiles, Chrome, Worker, Tmp string
	Poll                                      time.Duration
	Every, Headless, NoSandbox                bool
}

func parse(args []string, env func(string) string, stderr io.Writer) (config, error) {
	pick := func(k, def string) string {
		if v := strings.TrimSpace(env(k)); v != "" {
			return v
		}
		return def
	}
	host, _ := os.Hostname()
	fs := flag.NewFlagSet("aemarket-browser", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c config
	fs.StringVar(&c.URL, "url", pick("AEMARKET_URL", ""), "aemarket's address (AEMARKET_URL)")
	fs.StringVar(&c.Profiles, "profiles", pick("AEMARKET_BROWSER_PROFILES", "/profiles"), "where the browser profiles live, one per account (AEMARKET_BROWSER_PROFILES)")
	fs.StringVar(&c.Chrome, "chrome", pick("AEMARKET_BROWSER_CHROME", ""), "the Chromium binary; empty finds it (AEMARKET_BROWSER_CHROME)")
	fs.StringVar(&c.Worker, "worker", pick("AEMARKET_BROWSER_WORKER", host), "the worker's name in the job records")
	fs.StringVar(&c.Tmp, "tmp", os.TempDir(), "where a job's files are downloaded")
	fs.DurationVar(&c.Poll, "poll", 10*time.Second, "how long to wait after an empty queue")
	fs.BoolVar(&c.Every, "screenshots-every-step", true, "post a screenshot after every step, not only the failed and the last one")
	fs.BoolVar(&c.Headless, "headless", false, "run the browsers without a window (no browser view)")
	fs.BoolVar(&c.NoSandbox, "no-sandbox", yes(env("AEMARKET_BROWSER_NO_SANDBOX")), "run Chromium without its sandbox, for a container without user namespaces (AEMARKET_BROWSER_NO_SANDBOX)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	c.Token = strings.TrimSpace(env("AEMARKET_BROWSER_TOKEN"))
	switch {
	case c.URL == "":
		return c, errors.New("no aemarket address: set AEMARKET_URL or --url")
	case c.Token == "":
		return c, errors.New("no token: set AEMARKET_BROWSER_TOKEN to the token aemarket has")
	case !c.Headless && env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == "":
		return c, errors.New("no display: set DISPLAY to the Xvfb display (the browser view shows it), or pass --headless")
	}
	return c, nil
}

func main() {
	c, err := parse(os.Args[1:], os.Getenv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err != nil {
		log.Error("aemarket-browser", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	br := &cdpBrowsers{profiles: c.Profiles, chrome: c.Chrome, headless: c.Headless, noSandbox: c.NoSandbox, log: log}
	defer br.Close()
	w := &worker{api: newClient(c.URL, c.Token), browsers: br, name: c.Worker, every: c.Every, tmp: c.Tmp, log: log}
	log.Info("aemarket-browser started", "aemarket", c.URL, "profiles", c.Profiles, "worker", c.Worker)
	w.loop(ctx, c.Poll)
}

// yes reads a yes/no environment value.
func yes(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v != "" && v != "0" && v != "false" && v != "no"
}
