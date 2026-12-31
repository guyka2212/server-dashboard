// ServerDash shows what a server is doing and limits what apps may use.
//
// Copyright (c) 2026 guyka2212. Released under the MIT License.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/osservice"
	"github.com/guyka2212/server-dashboard/internal/store"
	"github.com/guyka2212/server-dashboard/internal/web"
)

var version = "dev"

//go:embed LICENSE
var license string

//go:embed THIRD_PARTY_NOTICES.txt
var notices string

const usage = `ServerDash - server dashboard

Usage:
  serverdash [run] [options]    run in this terminal
  serverdash start [options]    run in the background, and whenever the server starts
  serverdash stop               stop it until the next start of the server
  serverdash uninstall          remove the program (settings are kept)
  serverdash set-user           choose a new username and password
  serverdash licenses           show the licenses
  serverdash version            show the version

Options:
`

type options struct {
	listen, dataDir, cert, key string
	insecure                   bool
}

func main() {
	args := os.Args[1:]
	cmd := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	o, fl := parse(args)
	var err error
	switch cmd {
	case "run":
		err = osservice.Run(func(stop <-chan struct{}) error { return serve(o, stop) })
	case "start", "install":
		err = start(o, args)
	case "stop":
		var was bool
		if was, err = osservice.Stop(o.dataDir); err == nil && was {
			fmt.Println("ServerDash is stopped.")
		} else if err == nil {
			fmt.Println("ServerDash was not running in the background.")
		}
	case "uninstall":
		err = osservice.Uninstall(o.dataDir)
	case "set-user":
		err = setUser(o.dataDir)
	case "licenses":
		fmt.Printf("%s\n%s", license, notices)
	case "version":
		fmt.Println(version)
	default:
		fl.Usage()
		os.Exit(2)
	}
	if err != nil {
		log.SetFlags(0)
		log.Fatal("Error: ", err)
	}
}

func parse(args []string) (options, *flag.FlagSet) {
	var o options
	fl := flag.NewFlagSet("serverdash", flag.ExitOnError)
	fl.StringVar(&o.listen, "listen", "127.0.0.1:8787", "`address` to listen on; use 0.0.0.0:8787 to allow other computers")
	fl.StringVar(&o.dataDir, "data-dir", osservice.DataDir(), "`folder` for settings")
	fl.StringVar(&o.cert, "tls-cert", "", "certificate `file` (PEM)")
	fl.StringVar(&o.key, "tls-key", "", "private key `file` (PEM)")
	fl.BoolVar(&o.insecure, "insecure-http", false, "use plain HTTP even when reachable from other computers")
	fl.Usage = func() {
		fmt.Fprint(fl.Output(), usage)
		fl.PrintDefaults()
	}
	fl.Parse(args)
	if fl.NArg() > 0 {
		fl.Usage()
		os.Exit(2)
	}
	return o, fl
}

// tlsMode validates the options and reports whether to use HTTPS.
func (o options) tlsMode() (bool, error) {
	if (o.cert == "") != (o.key == "") {
		return false, errors.New("-tls-cert and -tls-key belong together")
	}
	host, _, err := net.SplitHostPort(o.listen)
	if err != nil {
		return false, fmt.Errorf("-listen: %w", err)
	}
	if o.cert != "" {
		return true, nil
	}
	ip := net.ParseIP(host)
	local := host == "localhost" || ip != nil && ip.IsLoopback()
	return !local && !o.insecure, nil
}

func (o options) url(secure bool) string {
	scheme := "http"
	if secure {
		scheme = "https"
	}
	host, port, _ := net.SplitHostPort(o.listen)
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		if host, _ = os.Hostname(); host == "" {
			host = "localhost"
		}
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

// firstAccount makes sure somebody can sign in. It asks for a username and a
// password, or makes them up if nobody is there to answer.
func firstAccount(st *store.Store) error {
	if a, err := st.Account(); err != nil || a.Username != "" {
		return err
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Println("Create your ServerDash user. It is stored only on this server.")
		return askAccount(st)
	}
	pw := store.RandomPassword()
	if err := st.SetAccount("admin", pw); err != nil {
		return err
	}
	// Straight to the output: it does not belong in the Windows event log.
	fmt.Printf("\n  Username: admin\n  Password: %s\n  Change them any time with: serverdash set-user\n\n", pw)
	return nil
}

// askAccount reads a username and a password, each on its own line.
func askAccount(st *store.Store) error {
	fd := int(os.Stdin.Fd())
	tty := term.IsTerminal(fd)
	in := bufio.NewReader(os.Stdin)
	for {
		if tty {
			fmt.Print("Username: ")
		}
		name, err := in.ReadString('\n')
		if err != nil {
			return fmt.Errorf("read the username: %w", err)
		}
		name = strings.TrimSpace(name)
		if !tty {
			pw, _ := in.ReadString('\n')
			return st.SetAccount(name, strings.TrimRight(pw, "\r\n"))
		}
		if err := store.CheckUsername(name); err != nil {
			fmt.Println("Sorry,", err)
			continue
		}
		fmt.Print("Password (not shown while you type): ")
		a, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return err
		}
		fmt.Print("Repeat the password: ")
		b, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return err
		}
		if string(a) != string(b) {
			fmt.Println("The passwords differ. Try again.")
			continue
		}
		if err := st.SetAccount(name, string(a)); err != nil {
			fmt.Println("Sorry,", err)
			continue
		}
		return nil
	}
}

// start runs ServerDash in the background, as a service where there are any.
// Without options it keeps those of the last time.
func start(o options, args []string) error {
	if err := osservice.Check(); err != nil { // before asking any questions
		return err
	}
	if !osservice.HasServices() && !hasOption(args) {
		if saved := osservice.SavedArgs(o.dataDir); len(saved) > 0 {
			args = saved
			o, _ = parse(args)
		}
	}
	secure, err := o.tlsMode()
	if err != nil {
		return err
	}
	st, err := store.Open(o.dataDir)
	if err != nil {
		return err
	}
	if err := firstAccount(st); err != nil {
		return err
	}
	if !osservice.HasServices() {
		atBoot, err := osservice.Background(args, o.dataDir, o.listen)
		if err != nil {
			return err
		}
		fmt.Printf("ServerDash is running in the background at %s\n", o.url(secure))
		if atBoot {
			fmt.Println("It also starts whenever the server starts.")
		} else {
			fmt.Print(noBoot)
		}
		return nil
	}
	if self, _ := os.Executable(); len(args) == 0 && osservice.Installed() && osservice.IsInstalledCopy(self) {
		if err := osservice.Resume(); err != nil {
			return err
		}
		fmt.Println("ServerDash is running in the background. It also starts whenever the server starts.")
		return nil
	}
	if err := osservice.Install(args); err != nil {
		return err
	}
	fmt.Printf("ServerDash is running in the background at %s\nIt also starts whenever the server starts.\n", o.url(secure))
	return nil
}

const noBoot = `
This system has nothing that could start programs by itself, so after it
restarts, run "serverdash start" again. In a GitHub Codespace, add this line to
.devcontainer/devcontainer.json to have it done for you:

  "postStartCommand": "sudo serverdash start"

`

// hasOption reports whether there are options besides the data folder.
func hasOption(args []string) bool {
	for i := 0; i < len(args); i++ {
		name, _, inline := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if name != "data-dir" {
			return true
		}
		if !inline {
			i++
		}
	}
	return false
}

func setUser(dir string) error {
	st, err := store.Open(dir)
	if err != nil {
		return err
	}
	if err := askAccount(st); err != nil {
		return err
	}
	fmt.Println("User saved.")
	return nil
}

func serve(o options, stop <-chan struct{}) error {
	secure, err := o.tlsMode()
	if err != nil {
		return err
	}
	st, err := store.Open(o.dataDir)
	if err != nil {
		return err
	}
	if err := firstAccount(st); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return err
	}
	mon := monitor.New(st, limits.New())
	srv := &http.Server{Handler: web.New(mon, st, secure), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute}
	if secure {
		var cert tls.Certificate
		if o.cert != "" {
			cert, err = tls.LoadX509KeyPair(o.cert, o.key)
		} else {
			cert, err = web.SelfSigned(st.Dir())
		}
		if err != nil {
			return err
		}
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	}
	go mon.Run(stop)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()
	log.Printf("ServerDash %s is running at %s", version, o.url(secure))
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
