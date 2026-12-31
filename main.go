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
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/guyka2212/server-dashboard/internal/config"
	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/osservice"
	"github.com/guyka2212/server-dashboard/internal/procs"
	"github.com/guyka2212/server-dashboard/internal/shortcuts"
	"github.com/guyka2212/server-dashboard/internal/store"
	"github.com/guyka2212/server-dashboard/internal/update"
	"github.com/guyka2212/server-dashboard/internal/web"
)

var version = "dev"

//go:embed LICENSE
var license string

//go:embed THIRD_PARTY_NOTICES.txt
var notices string

const usage = `ServerDash - server dashboard

Usage:
  serverdash start              run in the background, and whenever the server starts
                                (unless turn_on_start is false in config.conf)
  serverdash stop               stop it until the next start of the server
  serverdash restart            restart it, for example after changing config.conf
  serverdash update             install the newest version
  serverdash config             show and check the settings in config.conf
  serverdash config NAME VALUE  change a setting, for example: config title "My server"
  serverdash id list            show the ports in use and their IDs
  serverdash id set ID NAME     choose the name the website shows, 30 characters at most
  serverdash shortcut add NAME  make an icon on the website that runs your commands
  serverdash shortcut list      show the shortcuts
  serverdash shortcut remove NAME
  serverdash app new NAME       start an app of your own for Fast installs
  serverdash app new-tool NAME  start a tool that extends ServerDash
  serverdash app list           show your own apps and mistakes in them
  serverdash set-user           choose a new username and password
  serverdash run                run in this terminal
  serverdash uninstall          remove the program (settings are kept)
  serverdash licenses           show the licenses
  serverdash version            show the version

Options, to be written before NAME; start and restart save them in config.conf:
`

// options come from the command line and win over config.conf.
type options struct {
	listen, cert, key string
	insecure, atBoot  bool
	dataDir, config   string
	user              string
	rest              []string
	set               map[string]bool
}

func parse(args []string) (*options, *flag.FlagSet) {
	o := &options{set: map[string]bool{}}
	fl := flag.NewFlagSet("serverdash", flag.ExitOnError)
	fl.StringVar(&o.listen, "listen", "", "`address` to listen on; 0.0.0.0:8787 allows other computers")
	fl.StringVar(&o.dataDir, "data-dir", osservice.DataDir(), "`folder` for data")
	fl.StringVar(&o.config, "config", "", "settings `file`")
	fl.StringVar(&o.cert, "tls-cert", "", "certificate `file` (PEM)")
	fl.StringVar(&o.key, "tls-key", "", "private key `file` (PEM)")
	fl.BoolVar(&o.insecure, "insecure-http", false, "use plain HTTP even when reachable from other computers")
	fl.BoolVar(&o.atBoot, "at-boot", false, "with start: do nothing if turn_on_start is false in config.conf")
	fl.StringVar(&o.user, "user", "", "with shortcut add and app new-tool: `account` that runs the commands (default: yours)")
	fl.Usage = func() {
		fmt.Fprint(fl.Output(), usage)
		fl.PrintDefaults()
	}
	fl.Parse(args)
	fl.Visit(func(f *flag.Flag) { o.set[f.Name] = true })
	o.rest = fl.Args()
	return o, fl
}

// configPath is the settings file these options stand for.
func (o *options) configPath() string {
	switch {
	case o.set["config"]:
		return o.config
	case o.set["data-dir"]:
		return filepath.Join(o.dataDir, "config.conf")
	}
	return osservice.ConfigPath()
}

// places are the options that say where the files are. They cannot be in
// config.conf, so the service gets them on its command line.
func (o *options) places() []string {
	var a []string
	if o.set["data-dir"] {
		a = append(a, "-data-dir", absolute(o.dataDir))
	}
	if o.set["config"] {
		a = append(a, "-config", absolute(o.config))
	}
	return a
}

// inherit takes over where the files are from the running installation.
func (o *options) inherit(prev *options) {
	if !o.set["data-dir"] && !o.set["config"] {
		o.dataDir, o.config = prev.dataDir, prev.config
		for _, n := range []string{"data-dir", "config"} {
			o.set[n] = prev.set[n]
		}
	}
}

// settings are the options that belong in config.conf.
func (o *options) settings() [][2]string {
	var p [][2]string
	if o.set["listen"] {
		p = append(p, [2]string{"listen", o.listen})
	}
	if o.set["tls-cert"] {
		p = append(p, [2]string{"tls_cert", absolute(o.cert)})
	}
	if o.set["tls-key"] {
		p = append(p, [2]string{"tls_key", absolute(o.key)})
	}
	if o.set["insecure-http"] {
		v := "auto"
		if o.insecure {
			v = "false"
		}
		p = append(p, [2]string{"https", v})
	}
	return p
}

func absolute(name string) string {
	if a, err := filepath.Abs(name); err == nil && name != "" {
		return a
	}
	return name
}

func main() {
	args := os.Args[1:]
	cmd := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	o, fl := parse(args)
	if len(o.rest) > 0 && cmd != "config" && cmd != "id" && cmd != "shortcut" && cmd != "app" {
		fl.Usage()
		os.Exit(2)
	}
	prev, _ := parse(osservice.PreviousArgs(o.dataDir))
	if cmd != "run" {
		o.inherit(prev)
	}
	var err error
	switch cmd {
	case "run":
		err = osservice.Run(func(stop <-chan struct{}) error { return serve(o, stop) })
	case "start", "restart", "install":
		err = start(o, prev)
	case "stop":
		var was bool
		if was, err = osservice.Stop(o.dataDir); err == nil && was {
			fmt.Println("ServerDash is stopped.")
		} else if err == nil {
			fmt.Println("ServerDash was not running in the background.")
		}
	case "update":
		err = selfUpdate(o)
	case "config":
		err = configure(o, fl)
	case "shortcut":
		err = shortcut(o, fl)
	case "app":
		err = ownApps(o, fl)
	case "id":
		err = portIDs(o, fl)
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

func siteURL(c config.Config) string {
	scheme := "http"
	if c.Secure() {
		scheme = "https"
	}
	host, port, _ := net.SplitHostPort(c.Listen)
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

// start runs ServerDash in the background, as a service where there are any,
// replacing the one that may be running.
func start(o, prev *options) error {
	if err := osservice.Check(); err != nil { // before asking any questions
		return err
	}
	name := o.configPath()
	if o.atBoot && config.Exists(name) {
		if c, err := config.Load(name); err != nil {
			return err
		} else if !c.TurnOnStart {
			fmt.Println("Not started, because turn_on_start is false in", name)
			return nil
		}
	}
	var pairs [][2]string
	if !config.Exists(name) {
		pairs = prev.settings() // from a version that had no config.conf
	}
	pairs = append(pairs, o.settings()...)
	if err := config.Create(name); err != nil {
		return err
	}
	if err := config.Upgrade(name); err != nil {
		return err
	}
	if len(pairs) > 0 {
		if err := config.Set(name, pairs...); err != nil {
			return err
		}
	}
	// Find mistakes while the old one is still running.
	c, err := config.Load(name)
	if err != nil {
		return err
	}
	if c.TLSCert != "" {
		if _, err := tls.LoadX509KeyPair(c.TLSCert, c.TLSKey); err != nil {
			return err
		}
	}
	st, err := store.Open(o.dataDir)
	if err != nil {
		return err
	}
	if err := firstAccount(st); err != nil {
		return err
	}
	if err := osservice.StopLeftover(o.dataDir, c.Listen); err != nil {
		return err
	}
	atBoot := c.TurnOnStart
	if osservice.HasServices() {
		if err = osservice.Install(o.places(), atBoot); err == nil {
			err = osservice.WaitFor(c.Listen, nil)
		}
	} else {
		atBoot, err = osservice.Background(o.places(), o.dataDir, c.Listen, atBoot)
	}
	if err != nil {
		return err
	}
	fmt.Printf("ServerDash %s is running in the background at %s\n", version, siteURL(c))
	if !c.TurnOnStart {
		fmt.Println("It does not start with the server, because turn_on_start is false.")
	} else if atBoot {
		fmt.Println("It also starts whenever the server starts.")
	} else {
		fmt.Print(noBoot)
	}
	fmt.Println("Settings:", name)
	return nil
}

const noBoot = `
This system has nothing that could start programs by itself, so after it
restarts, run "serverdash start" again. In a GitHub Codespace, add this line to
.devcontainer/devcontainer.json to have it done for you:

  "postStartCommand": "sudo serverdash start -at-boot"

`

// configure shows and checks config.conf, or changes one setting in it.
func configure(o *options, fl *flag.FlagSet) error {
	name := o.configPath()
	switch len(o.rest) {
	case 0:
		if !config.Exists(name) {
			return fmt.Errorf("%s does not exist yet; \"serverdash start\" creates it", name)
		}
		if _, err := config.Load(name); err != nil {
			return err
		}
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(b), "\n") {
			if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
				fmt.Println(line)
			}
		}
		fmt.Printf("\nNo mistakes found in %s\n", name)
		return nil
	case 2:
		if err := config.Set(name, [2]string{o.rest[0], o.rest[1]}); err != nil {
			return err
		}
		fmt.Printf("Saved in %s\nTo use it now, run: serverdash restart\n", name)
		return nil
	}
	fl.Usage()
	os.Exit(2)
	return nil
}

// selfUpdate downloads the newest release and lets it install itself.
func selfUpdate(o *options) error {
	if !procs.Elevated() {
		return errors.New("run this as root (with sudo) or administrator")
	}
	from := update.Releases
	if s := os.Getenv("SERVERDASH_RELEASES"); s != "" {
		from = s
	}
	tag, err := update.Latest(from)
	if err != nil {
		return err
	}
	if tag == version {
		fmt.Printf("You already have the newest version, %s.\nIf the website looks older, run \"serverdash restart\".\n", version)
		return nil
	}
	fmt.Printf("Updating from %s to %s...\n", version, tag)
	st, err := store.Open(o.dataDir) // only administrators can write there
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(st.Dir(), "update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file, err := update.Download(from, tag, dir)
	if err != nil {
		return err
	}
	cmd := exec.Command(file, append([]string{"start"}, o.places()...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the update failed: %w", err)
	}
	return nil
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

func serve(o *options, stop <-chan struct{}) error {
	name := o.configPath()
	if err := config.Create(name); err != nil {
		log.Print("could not create the settings file: ", err)
	}
	conf, err := config.Load(name)
	if err != nil {
		return err
	}
	if err := conf.Override(o.settings()...); err != nil {
		return err
	}
	st, err := store.Open(o.dataDir)
	if err != nil {
		return err
	}
	if err := firstAccount(st); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", conf.Listen)
	if err != nil {
		return err
	}
	mon := monitor.New(st, limits.New(), conf)
	var own *installs.Folder
	if conf.OwnApps {
		own = &installs.Folder{Dir: o.ownAppsDir()}
	}
	var inst *installs.Manager
	if conf.FastInstalls {
		host, _, _ := net.SplitHostPort(conf.Listen)
		if inst, err = installs.New(st.Dir(), conf.InstallsDir, host, conf.InstallsPort, own); err != nil {
			return err
		}
	}
	var short *shortcuts.Manager
	if conf.Shortcuts {
		short, err = shortcuts.New(st.Dir(), func(used map[int]bool) int {
			if inst != nil {
				inst.Taken(used)
			}
			for n := conf.InstallsPort; n < min(conf.InstallsPort+400, 65536); n++ {
				if !used[n] && installs.Free("tcp", n) {
					return n
				}
			}
			return 0
		})
		if err != nil {
			return err
		}
		go short.Run(stop)
	}
	site := web.New(mon, st, conf, inst, short, own)
	site.Version = version
	var secure *tls.Config
	srv := &http.Server{Handler: site, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute}
	if conf.Secure() {
		var cert tls.Certificate
		if conf.TLSCert != "" {
			cert, err = tls.LoadX509KeyPair(conf.TLSCert, conf.TLSKey)
		} else {
			cert, err = web.SelfSigned(st.Dir())
		}
		if err != nil {
			return err
		}
		secure = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		ln = tls.NewListener(ln, secure)
	}
	site.ShowWindows(secure)
	defer site.StopBrowser()
	mon.OwnPorts = site.PortNames
	go mon.Run(stop)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()
	log.Printf("ServerDash %s is running at %s", version, siteURL(conf))
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
