package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/procs"
)

// ownAppsDir is where the user's own apps and tools are: next to config.conf,
// where only administrators can write.
func (o *options) ownAppsDir() string {
	return filepath.Join(filepath.Dir(o.configPath()), "my-apps")
}

// ownApps is "serverdash app list", "app new NAME" and "app new-tool NAME".
func ownApps(o *options, fl *flag.FlagSet) error {
	if !procs.Elevated() && !o.set["data-dir"] && !o.set["config"] {
		return errors.New("run this as root (sudo serverdash app ...) or administrator")
	}
	what, name := "list", ""
	if len(o.rest) > 0 {
		what, name = o.rest[0], strings.TrimSpace(strings.Join(o.rest[1:], " "))
	}
	dir := o.ownAppsDir()
	switch {
	case what == "list" && name == "":
		list, problems := (&installs.Folder{Dir: dir}).List()
		if len(list)+len(problems) == 0 {
			fmt.Println("There are no apps of your own yet. Start one with: serverdash app new NAME")
			return nil
		}
		fmt.Printf("In %s:\n\n", dir)
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "FOLDER\tNAME\tWHERE IT IS")
		for _, a := range list {
			where := "in Fast installs"
			if a.Tool {
				where = "on the home screen"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", a.ID, printable(a.Name), where)
		}
		if err := w.Flush(); err != nil {
			return err
		}
		for _, p := range problems {
			fmt.Printf("\nMistake in %s: %s\n", cmp.Or(printable(p.ID), dir), p.Text)
		}
		return nil
	case (what == "new" || what == "new-tool") && name != "":
		u, err := user.Current()
		if err != nil {
			return err
		}
		to, err := installs.Create(dir, name, what == "new-tool", cmp.Or(o.user, os.Getenv("SUDO_USER"), u.Username))
		if err != nil {
			return err
		}
		fmt.Printf("Made %s\n\n", to)
		if what == "new" {
			fmt.Printf("%q appears in Fast installs in a few seconds. Install it there.\n", name)
		} else {
			fmt.Printf("%q appears on the home screen in a few seconds.\n", name)
		}
		fmt.Println("Change its files to make it yours. All settings are explained here:\nhttps://github.com/guyka2212/server-dashboard/blob/main/HOWTOMAKEYOUROWNAPPS.md")
		return nil
	}
	fl.Usage()
	os.Exit(2)
	return nil
}
