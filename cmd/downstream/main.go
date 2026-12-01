// Command downstream is the Usenet downloader daemon.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"downstream/internal/api"
	"downstream/internal/config"
	"downstream/internal/engine"
	"downstream/internal/postproc"
	"downstream/internal/search"
	"downstream/internal/store"
	"downstream/internal/webui"
	"downstream/web"
)

// shutdownTimeout bounds how long open requests may take after SIGINT/SIGTERM;
// connections still open then are closed.
const shutdownTimeout = 10 * time.Second

// requestGrace is how long requests may keep running after SIGINT/SIGTERM.
// After that their contexts are cancelled, so long handlers (indexer test,
// NZB URL fetch) end before shutdownTimeout and run returns nil.
const requestGrace = 8 * time.Second

// dbFile is the SQLite database in the data dir.
const dbFile = "downstream.db"

// version is the release version. It is set at build time with
// -ldflags "-X main.version=<version>" (Makefile, Dockerfile) and is never
// written at run time, so it is the one package-level variable we allow.
var version = "dev"

// errVersion reports that --version was given; run prints the version and
// returns without starting the daemon.
var errVersion = errors.New("version requested")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr, requestGrace, shutdownTimeout)
	stop()
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "downstream:", err)
		os.Exit(1)
	}
}

// run starts the daemon and blocks until ctx is cancelled and the server has
// shut down, or until startup fails. With --version it prints the version to
// out and returns nil. After ctx is cancelled, open requests may run for grace
// before their contexts are cancelled; connections still open after timeout
// are closed (main passes requestGrace and shutdownTimeout).
func run(ctx context.Context, args []string, lookupEnv func(string) (string, bool), out, logOut io.Writer, grace, timeout time.Duration) error {
	cfg, err := loadConfig(args, lookupEnv, logOut)
	if errors.Is(err, errVersion) {
		if _, err := fmt.Fprintf(out, "downstream %s\n", version); err != nil {
			return fmt.Errorf("print version: %w", err)
		}
		return nil
	}
	if err != nil {
		return err
	}

	level, err := cfg.SlogLevel()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logHandler := slog.NewTextHandler(logOut, &slog.HandlerOptions{Level: level})
	logger := slog.New(logHandler)

	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	if cfg.APIKey == "" {
		key, path, created, err := config.LoadOrCreateAPIKey(cfg.DataDir)
		if err != nil {
			return fmt.Errorf("api key: %w", err)
		}
		cfg.APIKey = key
		if created {
			logger.InfoContext(ctx, "generated API key", "file", path)
		} else {
			logger.DebugContext(ctx, "loaded API key", "file", path)
		}
	}

	db, err := store.Open(ctx, filepath.Join(cfg.DataDir, dbFile))
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	// Closed last, after the engine's final checkpoint and the HTTP server.
	defer func() {
		if err := db.Close(); err != nil {
			logger.ErrorContext(ctx, "close database", "err", err)
		}
	}()
	tools := discoverTools(ctx, cfg.Tools, logger)
	pp := postproc.New(postproc.Deps{Store: db, Tools: tools, Logger: logger})
	// The engine runs post-processing under Run's context: cancelling it
	// kills a running tool (exec.CommandContext) before Run returns.
	eng := engine.New(engine.Deps{Store: db, Logger: logger, DataDir: cfg.DataDir, PostProc: pp})
	searcher := search.New(search.Deps{Store: db, Stats: db, Logger: logger})

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return fmt.Errorf("open embedded web UI: %w", err)
	}

	ui, err := webui.New(dist)
	if err != nil {
		return fmt.Errorf("web UI: %w", err)
	}

	// Request contexts ignore the signal so requests can finish, but are
	// cancelled once the grace period after the signal has passed.
	requestCtx, cancelRequests := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRequests()

	srv := &http.Server{
		Handler: api.NewRouter(api.Deps{
			Logger: logger,
			APIKey: cfg.APIKey,
			UI:     ui,
			Engine: eng,
			Store:  db,
			Search: searcher,
			Tools:  tools.Status(),

			TrustedProxies: cfg.TrustedProxies,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// Backstop against slow-body clients (login limiter decision, ROADMAP
		// M10). The largest body is an NZB upload capped at 100 MiB
		// (maxUploadBytes in internal/api/handlers.go), which 5 min still
		// allows at ~350 KB/s. It does not end long-lived SSE responses:
		// net/http clears the read deadline when it starts its background
		// read after the request body (connReader.startBackgroundRead), so
		// the handler's context stays live past it
		// (TestEventsStreamOutlivesReadTimeout). No WriteTimeout, because SSE
		// streams stay open.
		ReadTimeout: 5 * time.Minute,
		ErrorLog:    slog.NewLogLogger(logHandler, slog.LevelWarn),
		// Requests must not see the signal: Shutdown lets them finish. They are
		// cancelled via cancelRequests after the grace period.
		BaseContext: func(net.Listener) context.Context { return requestCtx },
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.InfoContext(ctx, "listening", "addr", ln.Addr().String(), "data_dir", cfg.DataDir)

	// The engine, the search service and the HTTP server stop in parallel:
	// open SSE streams end when the engine or the search service closes its
	// subscriptions, which lets srv.Shutdown finish. The engine saves its final checkpoint before Run returns.
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := eng.Run(gctx); err != nil {
			return fmt.Errorf("engine: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		if err := searcher.Run(gctx); err != nil {
			return fmt.Errorf("search: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve http: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		<-gctx.Done()
		logger.InfoContext(ctx, "shutting down")
		timer := time.AfterFunc(grace, cancelRequests)
		defer timer.Stop()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		err := srv.Shutdown(shutdownCtx)
		if !errors.Is(err, context.DeadlineExceeded) {
			if err != nil {
				return fmt.Errorf("shut down http server: %w", err)
			}
			return nil
		}
		// Cancelled request contexts do not unblock a handler that waits for
		// a stalled request body (a slow upload), so Shutdown would wait for it
		// until ReadTimeout. Cut those connections: the client gets no answer,
		// but the daemon exits cleanly, and the engine's final checkpoint runs
		// in its own goroutine regardless.
		logger.WarnContext(ctx, "closed connections still open after the shutdown timeout; their requests were cut", "timeout", timeout)
		if err := srv.Close(); err != nil {
			return fmt.Errorf("close http server: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return err //nolint:wrapcheck // every goroutine already wraps its errors
	}
	logger.InfoContext(ctx, "stopped")
	return nil
}

// discoverTools looks up par2, unrar and 7z once (docs/postproc.md,
// "Tools") and logs what it found. A missing tool disables only its stage,
// so it is a warning, not an error.
func discoverTools(ctx context.Context, paths config.Tools, logger *slog.Logger) *postproc.Tools {
	tools := postproc.Discover(ctx, postproc.ToolPaths{Par2: paths.Par2, Unrar: paths.Unrar, SevenZip: paths.SevenZip})
	for _, t := range tools.Status() {
		if t.Available {
			logger.InfoContext(ctx, "found tool", "tool", string(t.Name), "path", t.Path, "version", t.Version)
			continue
		}
		logger.WarnContext(ctx, "tool not available", "tool", string(t.Name), "reason", t.Message)
	}
	return tools
}

// loadConfig applies, in order: defaults, the config file, DOWNSTREAM_* env
// and command-line flags. It returns errVersion for --version before it
// reads any config.
func loadConfig(args []string, lookupEnv func(string) (string, bool), out io.Writer) (config.Config, error) {
	flags := flag.NewFlagSet("downstream", flag.ContinueOnError)
	// Parse errors are returned and printed once by main; only -h prints usage.
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "config.yaml", "path to config.yaml")
	dataDir := flags.String("data-dir", "", "data directory (overrides config and DOWNSTREAM_DATA_DIR)")
	showVersion := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(out)
			flags.Usage()
		}
		return config.Config{}, fmt.Errorf("%w (run with -h for usage)", err)
	}
	if *showVersion {
		return config.Config{}, errVersion
	}
	if flags.NArg() > 0 {
		return config.Config{}, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}

	// The default config.yaml is optional; a path given with --config is not.
	explicit := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			explicit = true
		}
	})

	cfg, err := config.Load(*configPath, explicit, lookupEnv)
	if err != nil {
		return config.Config{}, fmt.Errorf("load config: %w", err)
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}
	if err := cfg.Validate(); err != nil {
		return config.Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}
