// OpenRegia: web radio manager.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"openregia/internal/api"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
)

const usage = `OpenRegia %s

  openregia serve                         start the server
  openregia create-admin <email> [name]   create an administrator (asks for the password)
  openregia reset-password <email>        change the password and turn off two-step verification
  openregia backup [--media]              create a backup in /var/openregia/backups
  openregia restore <file>                restore a backup (with the server stopped)
  openregia healthcheck                   check that the server responds
`

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "healthcheck":
		err = healthcheck()
	case "create-admin", "reset-password":
		err = account(cmd, os.Args[2:])
	case "backup":
		err = backup(len(os.Args) > 2 && os.Args[2] == "--media")
	case "restore":
		if len(os.Args) != 3 {
			err = errors.New("specify the backup file")
			break
		}
		cfg := core.LoadConfig()
		f := os.Args[2]
		if _, e := os.Stat(f); e != nil {
			f = filepath.Join(cfg.DataDir, "backups", filepath.Base(f))
		}
		if err = core.Restore(cfg, f); err == nil {
			fmt.Println("Restore complete: now start OpenRegia.")
		}
	default:
		fmt.Printf(usage, core.Version)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// logFile writes to a file too, so the logs can be read from the management area.
type logFile struct {
	path string
	f    *os.File
	size int64
}

func (l *logFile) Write(b []byte) (int, error) {
	if l.f == nil || l.size > 5<<20 {
		if l.f != nil {
			l.f.Close()
			_ = os.Rename(l.path, l.path+".1")
		}
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return len(b), nil // a full disk must not stop the radio
		}
		l.f, l.size = f, 0
		if fi, err := f.Stat(); err == nil {
			l.size = fi.Size()
		}
	}
	n, _ := l.f.Write(b)
	l.size += int64(n)
	return len(b), nil
}

func serve() error {
	cfg := core.LoadConfig()
	_ = os.MkdirAll(cfg.DataDir, 0o755)
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, &logFile{path: filepath.Join(cfg.DataDir, "openregia.log")}), nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	app, err := core.New(cfg)
	if err != nil {
		return err
	}
	handler := api.New(app)
	fatal := make(chan error, 8)
	var servers []*http.Server
	listen := func(what, addr string) (net.Listener, error) {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		slog.Info("listening", "service", what, "address", addr)
		return l, nil
	}
	run := func(what string, srv *http.Server, l net.Listener) {
		servers = append(servers, srv)
		go func() {
			if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				fatal <- fmt.Errorf("%s: %w", what, err)
			}
		}()
	}
	quiet := slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelDebug)

	// Internal: Liquidsoap only, from this machine only.
	l, err := listen("internal", cfg.InternalAddr)
	if err != nil {
		return err
	}
	run("internal", &http.Server{Handler: app.InternalHandler(), ErrorLog: quiet}, l)

	// Management area and public pages.
	if l, err = listen("web", cfg.HTTPAddr); err != nil {
		return err
	}
	web := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
			app.ACMEChallenge(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: quiet}
	run("web", web, l)
	if l, err := listen("https", cfg.HTTPSAddr); err == nil { // answers only if a domain has been configured
		run("https", &http.Server{Handler: handler, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: quiet}, tls.NewListener(l, app.TLSConfig()))
	} else {
		slog.Warn("HTTPS not available", "err", err)
	}

	// Listeners and DJs.
	if l, err = listen("streaming", cfg.StreamAddr); err != nil {
		return err
	}
	ss := app.StreamServer()
	ss.ErrorLog = quiet
	run("streaming", ss, stream.IceListener{Listener: l})
	if l, err := listen("shoutcast", cfg.ShoutAddr); err == nil {
		go app.ServeShoutcast(l)
	} else {
		slog.Warn("Shoutcast input not available", "err", err)
	}
	if l, err := listen("sftp", cfg.SFTPAddr); err == nil {
		go func() {
			if err := app.ServeSFTP(l); err != nil {
				slog.Warn("SFTP not available", "err", err)
			}
		}()
	} else {
		slog.Warn("SFTP not available", "err", err)
	}

	app.Start()
	slog.Info("OpenRegia is ready", "version", core.Version)

	select {
	case <-ctx.Done():
	case err = <-fatal:
	}
	slog.Info("shutting down")
	app.Stop()
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, s := range servers {
		if s.Shutdown(sctx) != nil {
			s.Close()
		}
	}
	return err
}

func healthcheck() error {
	addr := core.LoadConfig().HTTPAddr
	c := http.Client{Timeout: 5 * time.Second}
	r, err := c.Get("http://127.0.0.1" + addr[strings.LastIndex(addr, ":"):] + "/healthz")
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", r.StatusCode)
	}
	return nil
}

func account(cmd string, args []string) error {
	if len(args) == 0 {
		return errors.New("specify the email address")
	}
	db, err := core.OpenDB(core.LoadConfig().DatabaseURL)
	if err != nil {
		return err
	}
	fmt.Print("New password: ") // from the keyboard: it stays out of the command history
	pw, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	pw = strings.TrimRight(pw, "\r\n")
	if err := core.ValidPassword(pw); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(args[0]))
	if cmd == "reset-password" {
		var u model.User
		if err := db.Where("email = ?", email).First(&u).Error; err != nil {
			return errors.New("no user with this email address")
		}
		if err := db.Model(&u).Updates(map[string]any{"password_hash": core.HashPassword(pw), "totp_secret": ""}).Error; err != nil {
			return err
		}
		db.Where("user_id = ?", u.ID).Delete(&model.Session{})
		fmt.Println("\nPassword changed.")
		return nil
	}
	if err := core.Migrate(db); err != nil {
		return err
	}
	var role model.Role
	if db.Where("is_super").First(&role).Error != nil {
		role = model.Role{Name: i18n.Note("administrator"), IsSuper: true, Global: []string{}}
		db.Create(&role)
	}
	u := model.User{Email: email, Name: strings.Join(args[1:], " "), PasswordHash: core.HashPassword(pw), Theme: "system", Roles: []model.Role{role}}
	if err := db.Create(&u).Error; err != nil {
		return errors.New("a user with this email address already exists")
	}
	fmt.Println("\nAdministrator created.")
	return nil
}

func backup(media bool) error {
	app, err := core.Attach(core.LoadConfig())
	if err != nil {
		return err
	}
	f, err := app.BackupLocal(media)
	if err == nil {
		fmt.Println("Backup created:", f)
	}
	return err
}
