// OpenRegia: gestionale per web radio.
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
	"openregia/internal/model"
	"openregia/internal/stream"
)

const usage = `OpenRegia %s

  openregia serve                         avvia il gestionale
  openregia create-admin <email> [nome]   crea un amministratore (chiede la password)
  openregia reset-password <email>        cambia la password e spegne la verifica in due passaggi
  openregia backup [--media]              crea un backup in /var/openregia/backups
  openregia restore <file>                ripristina un backup (a gestionale spento)
  openregia healthcheck                   controlla che il gestionale risponda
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
			err = errors.New("indica il file di backup")
			break
		}
		cfg := core.LoadConfig()
		f := os.Args[2]
		if _, e := os.Stat(f); e != nil {
			f = filepath.Join(cfg.DataDir, "backups", filepath.Base(f))
		}
		if err = core.Restore(cfg, f); err == nil {
			fmt.Println("Ripristino completato: ora avvia il gestionale.")
		}
	default:
		fmt.Printf(usage, core.Version)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Errore:", err)
		os.Exit(1)
	}
}

// logFile scrive anche su file, così i log si leggono dal gestionale.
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
			return len(b), nil // un disco pieno non deve fermare la radio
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
		slog.Info("in ascolto", "servizio", what, "indirizzo", addr)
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

	// Interno: solo Liquidsoap, solo da questa macchina.
	l, err := listen("interno", cfg.InternalAddr)
	if err != nil {
		return err
	}
	run("interno", &http.Server{Handler: app.InternalHandler(), ErrorLog: quiet}, l)

	// Gestionale e pagine pubbliche.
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
	if l, err := listen("web sicuro", cfg.HTTPSAddr); err == nil { // risponde solo se è stato configurato un dominio
		run("web sicuro", &http.Server{Handler: handler, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: quiet}, tls.NewListener(l, app.TLSConfig()))
	} else {
		slog.Warn("HTTPS non disponibile", "err", err)
	}

	// Ascoltatori e DJ.
	if l, err = listen("streaming", cfg.StreamAddr); err != nil {
		return err
	}
	ss := app.StreamServer()
	ss.ErrorLog = quiet
	run("streaming", ss, stream.IceListener{Listener: l})
	if l, err := listen("shoutcast", cfg.ShoutAddr); err == nil {
		go app.ServeShoutcast(l)
	} else {
		slog.Warn("ingresso Shoutcast non disponibile", "err", err)
	}
	if l, err := listen("sftp", cfg.SFTPAddr); err == nil {
		go func() {
			if err := app.ServeSFTP(l); err != nil {
				slog.Warn("SFTP non disponibile", "err", err)
			}
		}()
	} else {
		slog.Warn("SFTP non disponibile", "err", err)
	}

	app.Start()
	slog.Info("OpenRegia è pronta", "versione", core.Version)

	select {
	case <-ctx.Done():
	case err = <-fatal:
	}
	slog.Info("arresto in corso")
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
	if r.StatusCode != 200 {
		return fmt.Errorf("risposta %d", r.StatusCode)
	}
	return nil
}

func account(cmd string, args []string) error {
	if len(args) == 0 {
		return errors.New("indica l'email")
	}
	db, err := core.OpenDB(core.LoadConfig().DatabaseURL)
	if err != nil {
		return err
	}
	fmt.Print("Nuova password: ") // da tastiera: non resta nella cronologia dei comandi
	pw, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	pw = strings.TrimRight(pw, "\r\n")
	if err := core.ValidPassword(pw); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(args[0]))
	if cmd == "reset-password" {
		var u model.User
		if err := db.Where("email = ?", email).First(&u).Error; err != nil {
			return errors.New("nessun utente con questa email")
		}
		if err := db.Model(&u).Updates(map[string]any{"password_hash": core.HashPassword(pw), "totp_secret": ""}).Error; err != nil {
			return err
		}
		db.Where("user_id = ?", u.ID).Delete(&model.Session{})
		fmt.Println("\nPassword cambiata.")
		return nil
	}
	if err := core.Migrate(db); err != nil {
		return err
	}
	var role model.Role
	if db.Where("is_super").First(&role).Error != nil {
		role = model.Role{Name: "Amministratore", IsSuper: true, Global: []string{}}
		db.Create(&role)
	}
	u := model.User{Email: email, Name: strings.Join(args[1:], " "), PasswordHash: core.HashPassword(pw), Locale: "it", Theme: "system", Roles: []model.Role{role}}
	if err := db.Create(&u).Error; err != nil {
		return errors.New("esiste già un utente con questa email")
	}
	fmt.Println("\nAmministratore creato.")
	return nil
}

func backup(media bool) error {
	app, err := core.Attach(core.LoadConfig())
	if err != nil {
		return err
	}
	f, err := app.BackupLocal(media)
	if err == nil {
		fmt.Println("Backup creato:", f)
	}
	return err
}
