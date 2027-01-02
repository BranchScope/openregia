// OpenRegia: web radio manager.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"openregia/internal/api"
	"openregia/internal/core"
	"openregia/internal/gate"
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
  openregia restore "2026-12-31 09:42"    go back to a moment of the continuous backup (with the server stopped)
  openregia recovery-code                 make a new code that opens the secrets if the key gets lost
  openregia one-yes                       turn off the two yeses, when the second person is not there any more
  openregia unlock                        open the secrets with a recovery code, a password or a key
  openregia decrypt <file> <to>           turn an encrypted backup into a normal .tar.gz
  openregia healthcheck                   check that the server responds
`

func main() {
	core.SaveMemory()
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
		who := opener()
		if at, e := time.ParseInLocation("2006-01-02 15:04", os.Args[2], time.Local); e == nil { // a moment of the continuous backup
			var got time.Time
			if got, err = core.RestoreMoment(cfg, at.Add(59*time.Second), who); err == nil {
				fmt.Println("Everything is as it was on", got.Local().Format("2006-01-02 15:04:05"))
			}
		} else {
			f := os.Args[2]
			if _, e := os.Stat(f); e != nil {
				f = filepath.Join(cfg.DataDir, "backups", filepath.Base(f))
			}
			err = core.Restore(cfg, f, who)
		}
		if err == nil {
			err = unlock(who.Typed)
		}
		if err == nil {
			fmt.Println("Restore complete: now start OpenRegia.")
		}
	case "prepare": // not for people: openregia.sh runs it with the new version, while the one before is still on air
		err = core.Prepare(core.LoadConfig())
	case "on-air": // not for people: openregia.sh asks who would lose something if the connections were closed
		err = onAir()
	case "heard": // not for people: openregia.sh asks whether the stations are on air again after an update by itself
		err = core.WaitHeard()
	case "clean": // not for people: the server runs it to clean a recording
		err = core.CleanApart(context.Background(), os.Stdin, os.Stdout)
	case "tape": // not for people: the server runs it to mend an old recording
		err = core.MendApart(context.Background(), os.Stdin, os.Stdout)
	case "one-yes":
		err = oneYes()
	case "recovery-code":
		err = recoveryCode()
	case "unlock":
		err = unlock("")
	case "decrypt":
		if len(os.Args) != 4 {
			err = errors.New("specify the backup file and the file to write")
			break
		}
		err = decrypt(os.Args[2], os.Args[3])
	case "test-backup", "crowd", "fire-drill": // OpenRegia starts them by itself: see core/trial.go, core/crowd.go and core/drill.go
		work := map[string]func(context.Context, io.Reader, io.Writer) error{"test-backup": core.TryBackup, "crowd": core.Crowd, "fire-drill": core.FireDrill}[cmd]
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		err = work(ctx, os.Stdin, os.Stdout)
		stop()
	default:
		fmt.Printf(usage, core.Version)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// logFile writes to a file too, so the logs can be read from the management area. Nobody waits for the disk: neither does the sound.
type logFile struct {
	path string
	f    *os.File
	size int64
	in   chan []byte
	done chan struct{}
}

func openLog(path string) *logFile {
	l := &logFile{path: path, in: make(chan []byte, 1024), done: make(chan struct{})}
	go func() {
		defer close(l.done)
		for b := range l.in {
			if b == nil {
				return
			}
			l.write(b)
		}
	}()
	return l
}

// finish writes what is left, unless the disk does not answer.
func (l *logFile) finish() {
	wait := time.After(2 * time.Second)
	select {
	case l.in <- nil:
	case <-wait:
		return
	}
	select {
	case <-l.done:
	case <-wait:
	}
}

func (l *logFile) Write(b []byte) (int, error) {
	select {
	case l.in <- bytes.Clone(b):
	default: // the standard output has it
	}
	return len(b), nil
}

func (l *logFile) write(b []byte) {
	if l.f == nil || l.size > 5<<20 {
		if l.f != nil {
			l.f.Close()
			_ = os.Rename(l.path, l.path+".1")
		}
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return // a full disk must not stop the radio
		}
		l.f, l.size = f, 0
		if fi, err := f.Stat(); err == nil {
			l.size = fi.Size()
		}
	}
	n, _ := l.f.Write(b)
	l.size += int64(n)
}

func serve() error {
	cfg := core.LoadConfig()
	_ = os.MkdirAll(cfg.DataDir, 0o755)
	log := openLog(filepath.Join(cfg.DataDir, "openregia.log"))
	defer log.finish()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, log), nil)))
	signal.Ignore(syscall.SIGXFSZ) // a file that cannot grow is an error like the others, here and in the programs we start: the fire drill makes some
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
	webDoor := core.NewDoor(l.Addr()) // the carrier brings people here: see internal/carry
	run("web", web, webDoor)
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
	calls := gate.NewQueue(l.Addr())
	run("streaming", ss, stream.IceListener{Listener: l, Secure: app.StreamTLS(), Video: app.ServeRTMP, Rtc: calls.Put})
	streamDoor := core.NewDoor(l.Addr())
	run("streaming", ss, stream.IceListener{Listener: streamDoor, Secure: app.StreamTLS(), Video: app.ServeRTMP, Rtc: calls.Put})
	if err := app.OpenDoor(cfg.StreamAddr, calls); err != nil {
		slog.Warn("SRT and WebRTC not available", "err", err)
	}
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

	app.OpenDoors(webDoor, streamDoor)
	app.Start()
	slog.Info("OpenRegia is ready", "version", core.Version)

	again := false
	select {
	case <-ctx.Done():
	case err = <-fatal:
	case <-app.Again():
		again = true
	}
	slog.Info("shutting down")
	app.StopTests()
	lctx, left := context.WithTimeout(context.Background(), 60*time.Second)
	app.Leave(lctx) // while it is still on air
	left()
	web.SetKeepAlivesEnabled(false) // from now on nobody begins a request on a connection that is about to close
	stopped := make(chan struct{})
	go func() { app.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(15 * time.Second): // everything is saved while it happens: this is only a goodbye
		slog.Warn("something did not stop in time")
	}
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, s := range servers {
		if s.Shutdown(sctx) != nil {
			s.Close()
		}
	}
	if again { // the same program from the beginning, in the same place: whoever looks after it notices nothing
		self, err := os.Executable()
		if err == nil {
			err = syscall.Exec(self, os.Args, os.Environ())
		}
		return err
	}
	return err
}

func onAir() error {
	r, err := knock()
	if err != nil {
		return err
	}
	r.Body.Close()
	for _, n := range r.Header.Values("X-OpenRegia-Live") {
		n, _ = url.QueryUnescape(n)
		fmt.Println("live:", strings.ReplaceAll(n, "\n", " "))
	}
	return nil
}

func knock() (*http.Response, error) {
	addr := core.LoadConfig().HTTPAddr
	c := http.Client{Timeout: 5 * time.Second}
	return c.Get("http://127.0.0.1" + addr[strings.LastIndex(addr, ":"):] + "/healthz")
}

func healthcheck() error {
	r, err := knock()
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", r.StatusCode)
	}
	return nil
}

func oneYes() error {
	a, err := core.Attach(core.LoadConfig())
	if err != nil {
		return err
	}
	if err := a.OneYes(); err != nil {
		return err
	}
	fmt.Println("One yes is enough again, on the server and in every station.")
	return nil
}

func account(cmd string, args []string) error {
	if len(args) == 0 {
		return errors.New("specify the email address")
	}
	db, _, err := core.OpenDB(core.LoadConfig())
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

// ask returns a function that asks for what opens the secrets. Without a person at the keyboard there is no answer.
func ask(why string) func() string {
	in := int(os.Stdin.Fd())
	if !term.IsTerminal(in) {
		return nil
	}
	return func() string {
		fmt.Println(why)
		fmt.Print("Recovery code or backup password (Enter to go on without): ")
		b, _ := term.ReadPassword(in)
		fmt.Println()
		return strings.TrimSpace(string(b))
	}
}

// opener opens a backup of another server, with the code in RECOVERY_CODE or asking for it.
func opener() *core.Asker {
	i18n.Load(core.LoadConfig().LocalesDir)
	return &core.Asker{Typed: os.Getenv("RECOVERY_CODE"), Ask: ask("The key of this server doesn't open the backup.")}
}

func recoveryCode() error {
	app, err := core.Attach(core.LoadConfig())
	if err != nil {
		return err
	}
	code, err := app.NewRecoveryCode()
	if err == nil {
		fmt.Printf("\n    %s\n\nWrite it down and keep it away from this server: with it, and a backup, everything can be opened again.\nIt takes the place of the one before, and nobody can show it again.\n", code)
	}
	return err
}

// unlock opens the secrets that another key sealed, as after a restore on a new server.
func unlock(typed string) error {
	app, err := core.Attach(core.LoadConfig())
	if err != nil {
		return err
	}
	if !app.Sealed() { // a backup from before 1.8, or nothing to open
		return nil
	}
	again := ask("Some keys and passwords of this radio are sealed with a key that is not on this server.")
	for {
		if typed == "" {
			if again == nil {
				fmt.Println("Some keys and passwords are still locked: open them in System > Backups, or with: openregia unlock")
				return nil
			}
			if typed = again(); typed == "" {
				return nil
			}
		}
		if err := app.Unlock(typed); err == nil {
			fmt.Println("The secrets are open.")
			return nil
		} else {
			fmt.Println(err)
		}
		typed = ""
	}
}

func decrypt(from, to string) error {
	in, err := core.OpenBackup(core.LoadConfig(), from, opener())
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(to) // a piece of a backup is worse than none
	}
	return err
}

func backup(media bool) error {
	app, err := core.Attach(core.LoadConfig())
	if err != nil {
		return err
	}
	f, err := app.BackupLocal(media)
	if err == nil {
		fmt.Println("Backup created:", f)
		if !app.Recoverable() {
			fmt.Fprintln(os.Stderr, "The keys and passwords in it open only on this server: make a recovery code in System > Backups, or with the command recovery-code.")
		}
	}
	return err
}
