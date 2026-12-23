// Command ikki runs the ikki media tracker.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/providers"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/web"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(log)
	case "user":
		err = userCmd(args)
	case "backup":
		err = backupCmd(args)
	case "version":
		fmt.Println(version)
	case "health":
		err = healthCmd()
	default:
		fmt.Fprintf(os.Stderr, "usage: ikki [serve | user create -name N -password P [-admin] | backup FILE | health | version]\n")
		os.Exit(2)
	}
	if err != nil {
		log.Error(cmd+" failed", "err", err)
		os.Exit(1)
	}
}

func openStore(ctx context.Context, cfg config.Config) (*store.Store, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, err
	}
	d, err := db.Open(ctx, filepath.Join(cfg.DataDir, "ikki.db"))
	if err != nil {
		if werr := checkWritable(cfg.DataDir); werr != nil {
			return nil, werr
		}
		return nil, err
	}
	return &store.Store{DB: d}, nil
}

// checkWritable says who has to own the data directory when it cannot be
// written to; SQLite only reports "unable to open database file".
func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".write-*")
	if err == nil {
		f.Close()
		os.Remove(f.Name())
		return nil
	}
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	return fmt.Errorf("the data directory %s is not writable by user %d: run \"chown -R %d:%d\" on it, or use a named Docker volume",
		dir, os.Getuid(), os.Getuid(), os.Getgid())
}

func serve(log *slog.Logger) error {
	// Keep the heap small: return memory to the OS promptly.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(64 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer st.DB.Close()
	srv := &web.Server{Cfg: cfg, Store: st, Registry: providers.New(cfg, st), Version: version, Log: log}
	wireFeatures(ctx, srv)
	h := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 60 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		h.Shutdown(sctx)
	}()
	log.Info("ikki listening", "addr", cfg.Listen, "version", version, "sources", srv.Registry.Sources())
	if err := h.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func userCmd(args []string) error {
	if len(args) > 0 && args[0] == "reset-protection" {
		return resetProtection(args[1:])
	}
	if len(args) == 0 || args[0] != "create" {
		return errors.New("usage: ikki user create -name N -password P [-admin]\n       ikki user reset-protection -name N")
	}
	fs := flag.NewFlagSet("user create", flag.ExitOnError)
	name := fs.String("name", "", "user name")
	pw := fs.String("password", "", "password (min 8 chars)")
	admin := fs.Bool("admin", false, "make admin")
	fs.Parse(args[1:])
	if *name == "" || len(*pw) < 8 {
		return errors.New("name and a password of 8+ characters are required")
	}
	cfg := config.Load()
	ctx := context.Background()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer st.DB.Close()
	u, err := st.CreateUser(ctx, *name, *pw, "", cfg.DefaultLang)
	if err != nil {
		return err
	}
	if *admin {
		st.SetUserAdmin(ctx, u.ID, true)
	}
	fmt.Println("created", u.Name, u.ID)
	return nil
}

// resetProtection is the way back in for someone who lost both the
// authenticator app and the recovery codes, the only administrator included.
func resetProtection(args []string) error {
	fs := flag.NewFlagSet("user reset-protection", flag.ExitOnError)
	name := fs.String("name", "", "user name")
	fs.Parse(args)
	ctx := context.Background()
	st, err := openStore(ctx, config.Load())
	if err != nil {
		return err
	}
	defer st.DB.Close()
	u, err := st.UserByName(ctx, *name)
	if err != nil {
		return fmt.Errorf("user %q: %w", *name, err)
	}
	if err := st.ResetProtection(ctx, u.ID); err != nil {
		return err
	}
	fmt.Println("removed the authenticator app and passkeys of", u.Name)
	return nil
}

// backupCmd writes a consistent copy of the database while the server keeps running.
func backupCmd(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: ikki backup FILE")
	}
	cfg := config.Load()
	ctx := context.Background()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer st.DB.Close()
	return backupTo(ctx, st, filepath.Join(cfg.DataDir, "ikki.db"), args[0])
}

// backupTo copies the live database to file while the server keeps running.
// It writes a temporary file first, so a failed backup never removes the
// previous one, and it refuses to write over the database itself.
func backupTo(ctx context.Context, st *store.Store, dbPath, file string) error {
	src, err1 := filepath.Abs(dbPath)
	dst, err2 := filepath.Abs(file)
	if err1 != nil || err2 != nil {
		return errors.New("bad path")
	}
	if src == dst || strings.HasPrefix(dst, src+"-") { // the database, its -wal or -shm
		return errors.New("the backup must not be the database file itself")
	}
	tmp := dst + ".tmp"
	os.Remove(tmp)
	if _, err := st.DB.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// healthCmd exits 0 when the local server answers /healthz (for container health checks).
func healthCmd() error {
	return checkHealth(config.Load().Listen)
}

func checkHealth(addr string) error {
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
