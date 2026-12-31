package procs

import (
	"slices"
	"strings"
	"testing"

	"github.com/guyka2212/server-dashboard/internal/model"
)

func one(t *testing.T, ctx *Context, ps ...*model.Proc) *model.App {
	t.Helper()
	apps := Group(ps, ctx)
	if len(apps) != 1 {
		t.Fatalf("got %d apps, want 1: %+v", len(apps), apps)
	}
	return apps[0]
}

func TestGroupLinux(t *testing.T) {
	cid := strings.Repeat("ab", 32)
	ctx := &Context{Containers: map[string]Container{cid: {ID: cid, Name: "shop-db", Image: "docker.io/library/postgres:17", Runtime: "docker"}},
		Ports: map[int32][]uint32{77: {3000}}, LocalUnit: func(u string) bool { return u == "bot.service" }}
	node := func(cg, cwd string, args ...string) *model.Proc {
		return &model.Proc{PID: 77, Name: "node", Exe: "/usr/bin/node", Cwd: cwd, Args: args, Cgroup: cg}
	}
	for _, c := range []struct {
		label              string
		p                  *model.Proc
		id, name, category string
		mine, limitable    bool
	}{
		{"systemd service", &model.Proc{PID: 10, Name: "nginx", Exe: "/usr/sbin/nginx", Cgroup: "/system.slice/nginx.service"},
			"unit:nginx.service", "nginx", model.CatWeb, true, true},
		{"templated service", &model.Proc{PID: 10, Name: "postgres", Exe: "/usr/lib/postgresql/16/bin/postgres", Cgroup: "/system.slice/system-postgresql.slice/postgresql@16-main.service"},
			"unit:postgresql@16-main.service", "postgresql@16-main", model.CatDatabase, true, true},
		{"docker systemd driver", &model.Proc{PID: 10, Name: "postgres", Cgroup: "/system.slice/docker-" + cid + ".scope"},
			"container:shop-db", "shop-db", model.CatDatabase, true, true},
		{"docker cgroupfs driver", &model.Proc{PID: 10, Name: "postgres", Cgroup: "/docker/" + cid + "/init"},
			"container:shop-db", "shop-db", model.CatDatabase, true, true},
		{"kubernetes", &model.Proc{PID: 10, Name: "x", Cgroup: "/kubepods/pod1/" + strings.Repeat("cd", 32)},
			"container:cdcdcdcdcdcd", "cdcdcdcdcdcd", model.CatContainer, true, false},
		{"own service without port", &model.Proc{PID: 10, Name: "bot", Exe: "/opt/bot", Cgroup: "/system.slice/bot.service"},
			"unit:bot.service", "bot", model.CatApp, true, true},
		{"system service", &model.Proc{PID: 10, Name: "systemd-journal", Exe: "/usr/lib/systemd/systemd-journald", Cgroup: "/system.slice/systemd-journald.service"},
			"unit:systemd-journald.service", "systemd-journald", model.CatSystem, false, false},
		{"pm2 app", node("/system.slice/pm2-root.service", "/srv/shop", "node", "server.js"),
			"proc:node:/srv/shop/server.js", "shop/server.js", model.CatApp, true, true},
		{"already limited", node("/serverdash/abc", "/srv/shop", "node", "server.js"),
			"proc:node:/srv/shop/server.js", "shop/server.js", model.CatApp, true, true},
		{"launcher", node("/user.slice/user-0.slice/session-1.scope", "/srv/blog", "node", "/srv/blog/node_modules/.bin/next", "start"),
			"proc:node:/srv/blog/node_modules/.bin/next@/srv/blog", "blog (next)", model.CatApp, true, true},
		{"npm", node("/user.slice/session-1.scope", "/srv/shop", "npm start"),
			"tool:npm", "npm", model.CatSystem, false, true},
		{"npm on Windows", node("", "/srv/shop", "node", `C:\Program Files\nodejs\node_modules\npm\bin\npm-cli.js`, "start"),
			"tool:npm", "npm", model.CatSystem, false, true},
		{"nodemon", node("", "/srv/shop", "node", "/srv/shop/node_modules/.bin/nodemon", "server.js"),
			"tool:nodemon", "nodemon", model.CatSystem, false, true},
		{"pm2 itself", node("/system.slice/pm2-root.service", "/", "PM2 v5.3.0: God Daemon (/root/.pm2)"),
			"tool:pm2", "pm2", model.CatSystem, false, true},
		{"own script called npm-stats", node("", "/srv/shop", "node", "npm-stats.js"),
			"proc:node:/srv/shop/npm-stats.js", "shop/npm-stats.js", model.CatApp, true, true},
		{"user service", &model.Proc{PID: 10, Name: "x", Cgroup: "/user.slice/user-1000.slice/user@1000.service/app.slice/x.service"},
			"user-unit:/user.slice/user-1000.slice/user@1000.service/app.slice/x.service", "x", model.CatSystem, false, false},
		{"shell", &model.Proc{PID: 10, Name: "bash", Exe: "/usr/bin/bash", Cgroup: "/user.slice/user-0.slice/session-1.scope"},
			"proc:/usr/bin/bash", "bash", model.CatSystem, false, true},
		{"init", &model.Proc{PID: 1, Name: "systemd", Exe: "/usr/lib/systemd/systemd", Cgroup: "/init.scope"},
			"proc:/usr/lib/systemd/systemd", "systemd", model.CatSystem, false, false},
	} {
		t.Run(c.label, func(t *testing.T) {
			a := one(t, ctx, c.p)
			if a.ID != c.id || a.Name != c.name || a.Category != c.category || a.Mine != c.mine || a.Limitable != c.limitable {
				t.Errorf("got id=%q name=%q category=%q mine=%v limitable=%v (%s)", a.ID, a.Name, a.Category, a.Mine, a.Limitable, a.LimitNote)
			}
		})
	}
}

func TestGroupWindows(t *testing.T) {
	ctx := &Context{Windows: true, Services: map[int32][]WinService{
		10: {{"postgresql-x64-17", "PostgreSQL 17"}}, 20: {{"W3SVC", "World Wide Web"}, {"WAS", "WAS"}}, 30: {{"MyBot", "My bot"}}}}
	ps := []*model.Proc{
		{PID: 4, Name: "System"},
		{PID: 10, PPID: 5, Start: 1, Name: "pg_ctl.exe", Exe: `C:\Program Files\PostgreSQL\17\bin\pg_ctl.exe`},
		{PID: 11, PPID: 10, Start: 2, Name: "postgres.exe", Exe: `C:\Program Files\PostgreSQL\17\bin\postgres.exe`},
		{PID: 20, PPID: 5, Start: 1, Name: "svchost.exe", Exe: `C:\Windows\System32\svchost.exe`},
		{PID: 21, PPID: 20, Start: 2, Name: "w3wp.exe", Exe: `C:\Windows\System32\inetsrv\w3wp.exe`, Args: []string{"w3wp.exe", "-ap", "Shop", "-v", "v4.0"}},
		{PID: 30, PPID: 5, Start: 5, Name: "nssm.exe", Exe: `C:\nssm\nssm.exe`},
		{PID: 31, PPID: 30, Start: 6, Name: "node.exe", Exe: `C:\Program Files\nodejs\node.exe`, Args: []string{"node", `C:\bot\index.js`}},
		// Its parent's PID was reused by the bot service, so it is not part of it.
		{PID: 32, PPID: 30, Start: 3, Name: "python.exe", Exe: `C:\Python\python.exe`, Args: []string{"python", "app.py"}, Cwd: `C:\site\`},
	}
	got := map[string]*model.App{}
	for _, a := range Group(ps, ctx) {
		got[a.ID] = a
	}
	for id, want := range map[string]struct {
		name, cat string
		pids      int
		limitable bool
	}{
		"winsvc:postgresql-x64-17":   {"PostgreSQL 17", model.CatDatabase, 2, true},
		"iis:Shop":                   {"Shop (IIS)", model.CatWeb, 1, true},
		"winsvc:MyBot":               {"My bot", model.CatApp, 2, true},
		"proc:python:C:/site/app.py": {"site/app.py", model.CatApp, 1, true},
		"proc:svchost:W3SVC":         {"World Wide Web", model.CatSystem, 1, false},
		"proc:System":                {"System", model.CatSystem, 1, false},
	} {
		a := got[id]
		if a == nil {
			t.Errorf("%s is missing", id)
		} else if a.Name != want.name || a.Category != want.cat || len(a.PIDs) != want.pids || a.Limitable != want.limitable {
			t.Errorf("%s: %+v", id, a)
		}
	}
	if len(got) != 6 {
		t.Errorf("got %d apps", len(got))
	}
}

func TestScriptHidesSecrets(t *testing.T) {
	for _, c := range []struct {
		interp, want string
		args         []string
	}{
		{"python", "http.server", []string{"python3", "-u", "-m", "http.server", "--token", "s3cret"}},
		{"java", "/srv/app.jar", []string{"java", "-Dpassword=s3cret", "-Xmx1g", "-jar", "/srv/app.jar", "s3cret"}},
		{"java", "com.example.Main", []string{"java", "-cp", "/a:/b", "com.example.Main"}},
		{"node", "x.js", []string{"node", "-r", "dotenv/config", "x.js"}},
		{"node", "", []string{"node", "-e", "s3cret()"}},
		{"dotnet", "Shop.dll", []string{"dotnet", "Shop.dll"}},
	} {
		if got := script(c.interp, c.args); got != c.want {
			t.Errorf("%v: got %q, want %q", c.args, got, c.want)
		}
	}
}

func TestSharedMemoryCountedOnce(t *testing.T) {
	var ps []*model.Proc
	for i := range 4 {
		ps = append(ps, &model.Proc{PID: int32(10 + i), Name: "postgres", Exe: "/bin/postgres", RSS: 110, Shared: 100})
	}
	if a := one(t, &Context{}, ps...); a.Memory != 140 {
		t.Errorf("got %d, want 140", a.Memory)
	}
}

func TestParseContainers(t *testing.T) {
	out := map[string]Container{}
	parseContainers("id1\tweb/db,db\tredis:7\t0.0.0.0:80->80/tcp, [::]:80->80/tcp, 127.0.0.1:8000-8002->9000-9002/udp, 443/tcp\tShop\n\nbroken\n", "docker", out)
	if len(out) != 1 || out["id1"].Title != "Shop" || !slices.Equal(out["id1"].Ports, []uint32{80, 8000, 8001, 8002}) || out["id1"].Name != "db" || out["id1"].Image != "redis:7" {
		t.Errorf("%+v", out)
	}
}

// Runs on the real machine: we must at least find ourselves.
func TestList(t *testing.T) {
	var l Lister
	for range 2 {
		ps, err := l.List()
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range ps {
			if strings.HasPrefix(p.Name, "procs.test") {
				found = p.RSS > 0 && p.Exe != "" && len(p.Args) > 0 && p.Cwd != "" && p.Start > 0
			}
		}
		if !found {
			t.Fatal("this process is missing or incomplete")
		}
	}
	if _, err := Services(); err != nil {
		t.Error(err)
	}
}
