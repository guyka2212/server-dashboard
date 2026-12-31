package procs

import (
	"strings"

	"github.com/guyka2212/server-dashboard/internal/model"
)

// Prefixes matched against each word of the app, program and image names.
var databases = []string{"postgres", "mysql", "mariadb", "mongo", "redis", "valkey", "keydb", "memcached",
	"sqlservr", "mssql", "sqlserver", "oracle", "cassandra", "scylla", "clickhouse", "influx", "elasticsearch",
	"opensearch", "couchdb", "couchbase", "neo4j", "cockroach", "rethinkdb", "qdrant", "meilisearch",
	"typesense", "etcd", "firebird", "timescale", "surreal", "arangod", "milvus", "weaviate", "pgbouncer"}

var webServers = []string{"nginx", "apache", "httpd", "caddy", "traefik", "haproxy", "lighttpd", "w3wp",
	"tomcat", "envoy", "varnish", "openresty", "litespeed", "lshttpd", "cloudflared"}

// Operating system parts that nobody means by "the things I run".
var systemNames = []string{"systemd", "init", "dbus", "ssh", "cron", "atd", "polkit", "snapd", "networkd",
	"networkmanager", "resolved", "rsyslog", "syslog", "getty", "agetty", "udev", "udisks", "accounts",
	"avahi", "cups", "chrony", "ntp", "multipathd", "irqbalance", "thermald", "modemmanager", "unattended",
	"packagekit", "fwupd", "upower", "wpa", "login", "sudo", "su", "bash", "sh", "zsh", "fish", "dash", "tmux",
	"screen", "auditd", "firewalld", "tuned", "gssproxy", "rpcbind", "rpc", "dhclient", "dhcpcd", "containerd",
	"dockerd", "docker", "conmon", "lvm2", "qemu-ga", "walinuxagent", "waagent", "amazon", "google", "snmpd",
	"svchost", "lsass", "csrss", "smss", "wininit", "winlogon", "services", "system", "registry", "spoolsv",
	"explorer", "dwm", "conhost", "msmpeng", "nissrv", "powershell", "pwsh", "cmd", "less", "vim", "nano",
	"top", "htop", "spooler", "windefend", "serverdash", "pickup", "qmgr", "vmtoolsd", "vgauthservice", "winrm"}

// Never offer to limit these: starving them can lock up or crash the server.
var critical = map[string]bool{"systemd": true, "init": true, "dbus-daemon": true, "dbus-broker": true,
	"sshd": true, "systemd-journald": true, "systemd-logind": true, "systemd-udevd": true,
	"systemd-networkd": true, "systemd-resolved": true, "networkmanager": true, "containerd": true, "dockerd": true,
	"system": true, "registry": true, "secure system": true, "memory compression": true, "smss": true,
	"csrss": true, "wininit": true, "winlogon": true, "services": true, "lsass": true, "lsaiso": true,
	"svchost": true, "dwm": true, "fontdrvhost": true, "system idle process": true, "[system process]": true}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}

func anyPrefix(ws, prefixes []string) bool {
	for _, w := range ws {
		for _, p := range prefixes {
			if strings.HasPrefix(w, p) {
				return true
			}
		}
	}
	return false
}

func isSystemName(name string) bool {
	name = strings.ToLower(name)
	ws := words(name)
	for _, s := range systemNames {
		if name == s || len(ws) > 0 && (ws[0] == s || len(s) > 4 && strings.HasPrefix(ws[0], s)) {
			return true
		}
	}
	return false
}

func osPath(p string) bool {
	l := strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
	return len(l) > 3 && strings.HasPrefix(l[1:], ":/windows/")
}

func classify(a *model.App, id identity, ps []*model.Proc, ctx *Context) string {
	if a.ID == "self" || strings.HasPrefix(a.ID, "tool:") {
		return model.CatSystem
	}
	first := exeName(ps[0])
	var ws []string
	switch a.Kind {
	case model.KindContainer:
		ws = append(words(base(id.image)), words(first)...)
	case model.KindProcess:
		ws = words(first)
	default:
		ws = append(words(a.Target), words(a.Name)...)
		ws = append(ws, words(first)...)
	}
	switch {
	case strings.HasPrefix(a.ID, "iis:") || anyPrefix(ws, webServers):
		return model.CatWeb
	case anyPrefix(ws, databases):
		return model.CatDatabase
	case a.Kind == model.KindContainer:
		return model.CatContainer
	case strings.HasPrefix(a.ID, "proc:svchost:"):
		return model.CatSystem
	}
	if a.Kind == model.KindProcess {
		if isSystemName(first) || osPath(ps[0].Exe) {
			return model.CatSystem
		}
		if in := interpreter(ps[0]); in != "" {
			s := script(in, ps[0].Args)
			for _, dir := range []string{"/usr/bin/", "/usr/lib/", "/usr/libexec/", "/usr/share/", "/usr/sbin/"} {
				if strings.HasPrefix(s, dir) && len(a.Ports) == 0 {
					return model.CatSystem // distribution helper scripts
				}
			}
			return model.CatApp
		}
	} else {
		if isSystemName(a.Name) || isSystemName(a.Target) || osPath(ps[0].Exe) {
			return model.CatSystem
		}
		if a.Kind == model.KindSystemd && ctx.LocalUnit != nil && ctx.LocalUnit(a.Target) {
			return model.CatApp
		}
		if ctx.Windows {
			for _, p := range ps {
				if interpreter(p) != "" {
					return model.CatApp
				}
			}
		}
	}
	if len(a.Ports) > 0 {
		return model.CatApp
	}
	return model.CatSystem
}

func limitable(a *model.App, ps []*model.Proc) (bool, string) {
	switch {
	case a.ID == "self":
		return false, "This is the dashboard itself."
	case a.Kind == model.KindSystemdUser:
		return false, "Limits are not supported for per-user systemd services. Run it as a system service to limit it."
	case a.Kind == model.KindContainer && a.Runtime == "":
		return false, "This container is not managed by Docker or Podman (for example Kubernetes). Set its limits there."
	}
	for _, p := range ps {
		if p.PID <= 4 && a.Kind != model.KindContainer || critical[strings.ToLower(exeName(p))] && a.Kind != model.KindContainer {
			return false, "Limiting this part of the operating system could lock up the server."
		}
	}
	return true, ""
}
