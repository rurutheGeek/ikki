// Command ikki runs the ikki media tracker.
package main

import (
	"context"
	"database/sql"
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

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/providers"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/web"
)

// version is set by the image build. A binary built with "go build" knows it
// from the source it was built from.
var version = "dev"

func main() {
	if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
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
		fmt.Fprintf(os.Stderr, "usage: ikki [serve | user create|reset-password|reset-protection | backup FILE | health | version]\n")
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
	srv.FillPause = 2 * time.Second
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

const userUsage = `usage: ikki user create -name N -password P [-admin]
       ikki user reset-password -name N -password P
       ikki user reset-protection -name N`

func userCmd(args []string) error {
	if len(args) == 0 {
		return errors.New(userUsage)
	}
	fs := flag.NewFlagSet("user "+args[0], flag.ExitOnError)
	name := fs.String("name", "", "user name")
	pw, admin := new(string), new(bool)
	switch args[0] {
	case "create":
		admin = fs.Bool("admin", false, "make admin")
		fallthrough
	case "reset-password":
		pw = fs.String("password", "", "password (min 8 chars)")
	case "reset-protection":
	default:
		return errors.New(userUsage)
	}
	fs.Parse(args[1:])
	if *name == "" || (args[0] != "reset-protection" && len(*pw) < 8) {
		return errors.New("a name is required, and a password has 8 or more characters\n" + userUsage)
	}
	cfg := config.Load()
	ctx := context.Background()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer st.DB.Close()
	switch args[0] {
	case "create":
		return createUser(ctx, st, *name, *pw, *admin, cfg.DefaultLang)
	case "reset-password":
		return resetPassword(ctx, st, *name, *pw)
	}
	return resetProtection(ctx, st, *name)
}

func createUser(ctx context.Context, st *store.Store, name, password string, admin bool, lang string) error {
	u, err := st.CreateUser(ctx, name, password, "", lang)
	if err != nil {
		return err
	}
	if admin {
		if err := st.SetUserAdmin(ctx, u.ID, true); err != nil {
			return err
		}
	}
	fmt.Println("created", u.Name, u.ID)
	return nil
}

func findUser(ctx context.Context, st *store.Store, name string) (*store.User, error) {
	u, err := st.UserByName(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("there is no user named %q", name)
	}
	return u, err
}

// resetPassword is the way back in for an administrator who forgot the
// password and has no other administrator to ask. Like a reset on the users
// page, it logs the account out everywhere.
func resetPassword(ctx context.Context, st *store.Store, name, password string) error {
	u, err := findUser(ctx, st, name)
	if err != nil {
		return err
	}
	if err := st.SetPassword(ctx, u.ID, password); err != nil {
		return err
	}
	if err := auth.DeleteOtherSessions(ctx, st.DB, u.ID, ""); err != nil {
		return err
	}
	fmt.Println("changed the password of", u.Name)
	return nil
}

// resetProtection is the way back in for someone who lost both the
// authenticator app and the recovery codes, the only administrator included.
func resetProtection(ctx context.Context, st *store.Store, name string) error {
	u, err := findUser(ctx, st, name)
	if err != nil {
		return err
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

// backupTo copies the live database to file while the server keeps running. It
// refuses to write over the database itself.
func backupTo(ctx context.Context, st *store.Store, dbPath, file string) error {
	src, err1 := filepath.Abs(dbPath)
	dst, err2 := filepath.Abs(file)
	if err1 != nil || err2 != nil {
		return errors.New("bad path")
	}
	if src == dst || strings.HasPrefix(dst, src+"-") { // the database, its -wal or -shm
		return errors.New("the backup must not be the database file itself")
	}
	return db.Backup(ctx, st.DB, dst)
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
