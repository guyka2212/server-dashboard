package main

import (
	"bufio"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/guyka2212/server-dashboard/internal/procs"
	"github.com/guyka2212/server-dashboard/internal/shortcuts"
)

// shortcut is "serverdash shortcut list", "add NAME" and "remove NAME".
func shortcut(o *options, fl *flag.FlagSet) error {
	if !procs.Elevated() && !o.set["data-dir"] {
		return errors.New("run this as root (sudo serverdash shortcut ...) or administrator")
	}
	list, err := shortcuts.List(o.dataDir)
	if err != nil {
		return err
	}
	what, name := "list", ""
	if len(o.rest) > 0 {
		what, name = o.rest[0], strings.TrimSpace(strings.Join(o.rest[1:], " "))
	}
	switch {
	case what == "list" && name == "":
		if len(list) == 0 {
			fmt.Println("There are no shortcuts yet. Make one with: serverdash shortcut add NAME")
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "NAME\tACCOUNT\tPORT\tCOMMANDS")
		for _, s := range list {
			port := "-"
			if s.Port > 0 {
				port = strconv.Itoa(s.Port)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", printable(s.Name), printable(s.User), port, printable(strings.ReplaceAll(s.Commands, "\n", "; ")))
		}
		return w.Flush()
	case what == "add" && name != "":
		s := shortcuts.Shortcut{Name: name, User: o.user, Commands: "-"}
		if err := s.Check(); err != nil {
			return err
		}
		if s.User == "" || runtime.GOOS == "windows" {
			u, err := user.Current()
			if err != nil {
				return err
			}
			s.User = u.Username
			if runtime.GOOS != "windows" {
				s.User = cmp.Or(os.Getenv("SUDO_USER"), s.User)
			}
		}
		fmt.Printf("Type the commands, one on each line. They run as %s.\nPress Enter on an empty line when you are done.\n", s.User)
		in := bufio.NewScanner(os.Stdin)
		var lines []string
		for in.Scan() && strings.TrimSpace(in.Text()) != "" {
			lines = append(lines, in.Text())
		}
		s.Commands = strings.Join(lines, "\n")
		fmt.Print("Port of its web page, such as 3000 (Enter = none): ")
		if in.Scan() && strings.TrimSpace(in.Text()) != "" {
			if s.Port, err = strconv.Atoi(strings.TrimSpace(in.Text())); err != nil || s.Port < 1 {
				return errors.New("the port is a number from 1 to 65535")
			}
		}
		if err := in.Err(); err != nil {
			return err
		}
		if s, err = shortcuts.Save(o.dataDir, s); err == nil {
			fmt.Printf("\nSaved. %q appears on the website in a few seconds.\n", s.Name)
		}
		return err
	case what == "remove" && name != "":
		for _, s := range list {
			if strings.EqualFold(s.Name, name) {
				if err := shortcuts.Delete(o.dataDir, s.ID); err != nil {
					return err
				}
				fmt.Printf("%q is removed. If it was running, it still is.\n", s.Name)
				return nil
			}
		}
		return fmt.Errorf(`there is no shortcut called %q; "serverdash shortcut list" shows them`, name)
	}
	fl.Usage()
	os.Exit(2)
	return nil
}
