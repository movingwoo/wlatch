package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"wlatch/internal/audit"
	"wlatch/internal/config"
	"wlatch/internal/httpx"
	"wlatch/internal/invite"
	"wlatch/internal/session"
	"wlatch/internal/store"
)

var version = "dev"

const usage = `Usage: wlatch [--config FILE] COMMAND

  version
  doctor
  serve
  init [--name NAME] [--ttl 24h]
  invite (--name NAME | --user ID) [--ttl 24h]
  invites
  invite revoke (ID | --all)
  users
  user (disable | enable) ID
  passkeys [--user ID]
  passkey rename ID LABEL
  passkey delete ID
  sessions revoke (--user ID | --all)

Configuration (in order): --config, WLATCH_CONFIG, installed config, ./wlatch.yaml.
  Linux: /etc/wlatch/config.yaml
  macOS: ~/Library/Application Support/W-Latch/config.yaml
Relative database paths start in the configuration file's directory.
WLATCH_* environment variables override YAML settings.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, logs io.Writer) error {
	fs := flag.NewFlagSet("wlatch", flag.ContinueOnError)
	fs.SetOutput(logs)
	path := fs.String("config", os.Getenv("WLATCH_CONFIG"), "YAML configuration file")
	fs.Usage = func() { fmt.Fprint(logs, usage) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	args = fs.Args()
	if len(args) == 0 {
		return errors.New(usage)
	}
	if len(args) == 1 && args[0] == "version" {
		_, err := fmt.Fprintln(out, version)
		return err
	}
	if args[0] == "help" {
		_, err := fmt.Fprint(out, usage)
		return err
	}
	if *path == "" {
		discovered, err := config.Discover()
		if err != nil {
			return err
		}
		*path = discovered
	}
	if args[0] == "doctor" {
		if len(args) != 1 {
			return errors.New(usage)
		}
		return doctor(ctx, *path, out)
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	var level slog.Level
	if err = level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: level})))
	ctx = audit.WithRecoveryLog(ctx, logs)
	openDB := store.OpenExisting
	switch args[0] {
	case "init":
		return createInvite(ctx, cfg, out, true, args[1:])
	case "invite":
		if len(args) == 1 || args[1] != "revoke" {
			return createInvite(ctx, cfg, out, false, args[1:])
		}
	case "serve":
		if len(args) != 1 {
			return errors.New(usage)
		}
		openDB = store.Open
	}
	db, err := openDB(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()
	a := admin{db: db, cfg: cfg, out: out}
	return a.dispatch(ctx, args[0], args[1:])
}

type admin struct {
	db  *store.DB
	cfg config.Config
	out io.Writer
}

func (a *admin) dispatch(ctx context.Context, cmd string, args []string) error {
	switch cmd {
	case "serve":
		if len(args) == 0 {
			return a.serve(ctx)
		}
	case "invite":
		if len(args) != 2 || args[0] != "revoke" {
			break
		}
		if args[1] == "--all" {
			return invite.Revoke(ctx, a.db, 0)
		}
		id, err := positiveID(args[1])
		if err != nil {
			return err
		}
		return invite.Revoke(ctx, a.db, id)
	case "users", "invites":
		if len(args) == 0 {
			return a.list(ctx, cmd, 0)
		}
	case "passkeys":
		if len(args) == 0 {
			return a.list(ctx, cmd, 0)
		}
		id, err := userOption(args)
		if err != nil {
			return err
		}
		return a.list(ctx, cmd, id)
	case "sessions":
		if len(args) < 2 || args[0] != "revoke" {
			break
		}
		if len(args) == 2 && args[1] == "--all" {
			return session.Revoke(ctx, a.db, 0)
		}
		id, err := userOption(args[1:])
		if err != nil {
			return err
		}
		return session.Revoke(ctx, a.db, id)
	case "user", "passkey":
		if cmd == "passkey" && len(args) == 3 && args[0] == "rename" {
			id, err := positiveID(args[1])
			if err != nil {
				return err
			}
			return a.renamePasskey(ctx, id, args[2])
		}
		if len(args) != 2 {
			break
		}
		id, err := positiveID(args[1])
		if err != nil {
			return err
		}
		if cmd == "passkey" && args[0] == "delete" {
			return session.DeleteKey(ctx, a.db, id)
		}
		if cmd == "user" && (args[0] == "enable" || args[0] == "disable") {
			return session.SetDisabled(ctx, a.db, id, args[0] == "disable")
		}
	}
	return errors.New(usage)
}

func positiveID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("positive numeric ID required")
	}
	return id, nil
}

func userOption(args []string) (int64, error) {
	if len(args) != 2 || args[0] != "--user" {
		return 0, errors.New("expected --user ID")
	}
	return positiveID(args[1])
}

func createInvite(ctx context.Context, cfg config.Config, out io.Writer, first bool, args []string) error {
	fs := flag.NewFlagSet("invite", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	name := fs.String("name", "", "new user name")
	var user string
	if !first {
		fs.StringVar(&user, "user", "", "existing user ID")
	} else {
		*name = "Owner"
	}
	ttl := fs.Duration("ttl", cfg.InviteDefaultTTL, "invite lifetime")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New(usage)
	}
	var id int64
	if user != "" {
		var err error
		if id, err = positiveID(user); err != nil {
			return err
		}
	}
	openDB := store.OpenExisting
	if first {
		openDB = store.Open
	}
	db, err := openDB(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()
	token, err := invite.Create(ctx, db, *name, id, *ttl, first)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, cfg.RegistrationOrigin+cfg.PathPrefix+"/register#"+token)
	return err
}

func (a *admin) serve(ctx context.Context) error {
	app, err := httpx.New(a.cfg, a.db)
	if err != nil {
		return err
	}
	srv := app.HTTPServer()
	listener, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go app.Maintain(ctx)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	slog.Info("gate.listening", "listen", listener.Addr().String())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := srv.Shutdown(shutdown); err != nil {
			srv.Close()
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
