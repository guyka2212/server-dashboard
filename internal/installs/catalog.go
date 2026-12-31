// Package installs is "Fast installs": it installs and runs well-known apps
// with Docker.
package installs

// Field is something the user can choose. Its value replaces {key} in the
// environment of the containers.
type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Hint     string   `json:"hint,omitempty"`
	Type     string   `json:"type"` // text, password, number, select or check
	Default  string   `json:"default"`
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required,omitempty"`
	Fixed    bool     `json:"fixed,omitempty"`  // cannot change after the installation
	Min, Max int      `json:"-"`                // for numbers
	Random   bool     `json:"random,omitempty"` // a password is made up if it is empty
	Agree    string   `json:"agree,omitempty"`  // a check that is needed, with this link
}

// Port is a port of a container that is opened on the server.
type Port struct {
	Key       string
	Label     string
	Container int
	Host      int // suggestion
	Proto     string
}

// Volume is a folder that is kept. Dir is inside the app's own folder, or the
// shared media folder if it starts with "/media".
type Volume struct {
	Dir, Path string
	ReadOnly  bool
	UID       int    // owner, for containers that do not run as root
	Server    string // any folder of the server instead of Dir
}

// Service is one container.
type Service struct {
	Name    string // empty for the main one
	Image   string
	Build   string // folder with a Dockerfile that makes the image
	Env     map[string]string
	Args    []string
	Volumes []Volume
	Host    bool // uses the network of the server directly
	Shm     string
	GPU     bool // may use an NVIDIA card
}

// App is an entry of the catalog.
type App struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Category string    `json:"category"`
	Text     string    `json:"text"`
	Site     string    `json:"site"`
	Note     string    `json:"note,omitempty"` // what to do after the installation
	Fields   []Field   `json:"fields"`
	Public   bool      `json:"public"`         // suggestion for opening the ports to other devices
	Web      string    `json:"-"`              // key of the port with the web page
	Path     string    `json:"-"`              // where the page is
	Command  []string  `json:"-"`              // runs what is typed in the console
	Hint     string    `json:"hint,omitempty"` // for the console
	Ports    []Port    `json:"-"`
	Services []Service `json:"-"`

	// Own is whether the user made it. Definition is its app.json then.
	Own        bool   `json:"own,omitempty"`
	Definition string `json:"-"`
}

func port(key, label string, container, host int, proto string) Port {
	return Port{key, label, container, host, proto}
}

const media = "Put your files in the media folder shown below. File Browser can upload them from here."

// Catalog are the apps that can be installed. The first service is the main one.
var Catalog = []App{
	{ID: "minecraft", Name: "Minecraft Java", Category: "Games", Text: "A Minecraft server for the Java edition.", Site: "https://docker-minecraft-server.readthedocs.io/",
		Note: "The first start takes a few minutes. Friends connect to the address of this server; without an open port on your router, use playit.gg.", Public: true,
		Fields: []Field{
			{Key: "eula", Label: "I agree to the Minecraft EULA", Type: "check", Default: "false", Agree: "https://www.minecraft.net/eula"},
			{Key: "type", Label: "Kind of server", Type: "select", Default: "VANILLA", Options: []string{"VANILLA", "PAPER", "FABRIC", "FORGE", "NEOFORGE", "PURPUR"}},
			{Key: "version", Label: "Minecraft version", Hint: "For example 1.21.4, or LATEST.", Type: "text", Default: "LATEST", Required: true},
			{Key: "memory", Label: "RAM for the game, GB", Type: "number", Default: "2", Min: 1, Max: 256},
			{Key: "motd", Label: "Text in the server list", Type: "text", Default: "A Minecraft server"},
			{Key: "players", Label: "Most players at once", Type: "number", Default: "20", Min: 1, Max: 1000},
			{Key: "difficulty", Label: "Difficulty", Type: "select", Default: "easy", Options: []string{"peaceful", "easy", "normal", "hard"}},
			{Key: "ops", Label: "Player who may use commands", Hint: "Your name in the game. Empty = nobody.", Type: "text"},
		},
		Command: []string{"rcon-cli"}, Hint: "A command for the game, such as: say hello",
		Ports: []Port{port("game", "Game port", 25565, 25565, "tcp")},
		Services: []Service{{Image: "itzg/minecraft-server:latest", Volumes: []Volume{{Dir: "data", Path: "/data", UID: 1000}},
			Env: map[string]string{"EULA": "{eula}", "TYPE": "{type}", "VERSION": "{version}", "MEMORY": "{memory}G", "MOTD": "{motd}", "MAX_PLAYERS": "{players}",
				"DIFFICULTY": "{difficulty}", "OPS": "{ops}", "TZ": "{tz}"}}}},
	{ID: "minecraft-bedrock", Name: "Minecraft Bedrock", Category: "Games", Text: "A Minecraft server for phones, consoles and Windows.", Site: "https://github.com/itzg/docker-minecraft-bedrock-server",
		Note: "Friends connect to the address of this server with the game port (UDP).", Public: true,
		Fields: []Field{
			{Key: "eula", Label: "I agree to the Minecraft EULA", Type: "check", Default: "false", Agree: "https://www.minecraft.net/eula"},
			{Key: "name", Label: "Name of the server", Type: "text", Default: "Bedrock server", Required: true},
			{Key: "mode", Label: "Game mode", Type: "select", Default: "survival", Options: []string{"survival", "creative", "adventure"}},
			{Key: "difficulty", Label: "Difficulty", Type: "select", Default: "easy", Options: []string{"peaceful", "easy", "normal", "hard"}},
			{Key: "players", Label: "Most players at once", Type: "number", Default: "10", Min: 1, Max: 1000},
		},
		Command: []string{"send-command"}, Hint: "A command for the game, such as: say hello",
		Ports: []Port{port("game", "Game port", 19132, 19132, "udp")},
		Services: []Service{{Image: "itzg/minecraft-bedrock-server:latest", Volumes: []Volume{{Dir: "data", Path: "/data", UID: 1000}},
			Env: map[string]string{"EULA": "{eula}", "SERVER_NAME": "{name}", "GAMEMODE": "{mode}", "DIFFICULTY": "{difficulty}", "MAX_PLAYERS": "{players}", "TZ": "{tz}"}}}},
	{ID: "playit", Name: "playit.gg", Category: "Network", Text: "Lets friends join your game server without opening a port on your router.", Site: "https://playit.gg/",
		Note:   "Add your tunnels on playit.gg. The local address of a game on this server is 127.0.0.1 with its game port.",
		Fields: []Field{{Key: "secret", Label: "Secret key", Hint: "Sign in at playit.gg, add an agent of the type Docker and copy its key.", Type: "password", Required: true}},
		Services: []Service{{Image: "ghcr.io/playit-cloud/playit-agent:latest", Host: true, Env: map[string]string{"SECRET_KEY": "{secret}"},
			Volumes: []Volume{{Dir: "data", Path: "/var/lib/playit"}}}}},
	{ID: "cloudflared", Name: "Cloudflare Tunnel", Category: "Network", Text: "cloudflared puts your websites online under your own domain, without open ports.", Site: "https://one.dash.cloudflare.com/",
		Note:     "Choose what the tunnel opens in the Cloudflare dashboard. A website on this server is http://localhost with its port.",
		Fields:   []Field{{Key: "token", Label: "Tunnel token", Hint: "In the Cloudflare dashboard, create a tunnel and copy the long text after --token.", Type: "password", Required: true}},
		Services: []Service{{Image: "cloudflare/cloudflared:latest", Host: true, Args: []string{"tunnel", "--no-autoupdate", "run"}, Env: map[string]string{"TUNNEL_TOKEN": "{token}"}}}},
	{ID: "jellyfin", Name: "Jellyfin", Category: "Media", Text: "Your own films, series and music, free and without an account.", Site: "https://jellyfin.org/", Note: media + " In Jellyfin, they are in /media.",
		Web: "web", Ports: []Port{port("web", "Port", 8096, 8096, "tcp")},
		Services: []Service{{Image: "jellyfin/jellyfin:latest", GPU: true, Env: map[string]string{"TZ": "{tz}"},
			Volumes: []Volume{{Dir: "config", Path: "/config"}, {Dir: "cache", Path: "/cache"}, {Dir: "/media", Path: "/media", ReadOnly: true}}}}},
	{ID: "plex", Name: "Plex", Category: "Media", Text: "Your films, series and music on every device, with a Plex account.", Site: "https://www.plex.tv/", Note: media + " In Plex, they are in /media.",
		Fields: []Field{{Key: "claim", Label: "Claim code", Hint: "Connects the server to your account. Get it at plex.tv/claim; it works for 4 minutes.", Type: "text", Fixed: true}},
		Web:    "web", Path: "/web/index.html", Ports: []Port{port("web", "Port", 32400, 32400, "tcp")},
		Services: []Service{{Image: "plexinc/pms-docker:latest", GPU: true, Env: map[string]string{"PLEX_CLAIM": "{claim}", "TZ": "{tz}"},
			Volumes: []Volume{{Dir: "config", Path: "/config"}, {Dir: "transcode", Path: "/transcode"}, {Dir: "/media", Path: "/media", ReadOnly: true}}}}},
	{ID: "immich", Name: "Immich", Category: "Media", Text: "Photos and videos from your phone, backed up to your own server.", Site: "https://immich.app/",
		Note:   "Needs about 6 GB of RAM. Keep another backup of your photos as well.",
		Fields: []Field{{Key: "password", Label: "Database password", Hint: "Only used between the parts of Immich.", Type: "password", Random: true, Fixed: true}},
		Web:    "web", Ports: []Port{port("web", "Port", 2283, 2283, "tcp")},
		Services: []Service{
			{Image: "ghcr.io/immich-app/immich-server:v4", Volumes: []Volume{{Dir: "library", Path: "/data"}},
				Env: map[string]string{"DB_HOSTNAME": "database", "DB_USERNAME": "postgres", "DB_PASSWORD": "{password}", "DB_DATABASE_NAME": "immich", "REDIS_HOSTNAME": "redis", "TZ": "{tz}"}},
			{Name: "immich-machine-learning", Image: "ghcr.io/immich-app/immich-machine-learning:v4", Volumes: []Volume{{Dir: "models", Path: "/cache"}}},
			{Name: "redis", Image: "valkey/valkey:9"},
			{Name: "database", Image: "ghcr.io/immich-app/postgres:19-vectorchord1.5.0", Shm: "128m", Volumes: []Volume{{Dir: "database", Path: "/var/lib/postgresql/data"}},
				Env: map[string]string{"POSTGRES_USER": "postgres", "POSTGRES_PASSWORD": "{password}", "POSTGRES_DB": "immich", "POSTGRES_INITDB_ARGS": "--data-checksums"}},
		}},
	{ID: "homeassistant", Name: "Home Assistant", Category: "Home", Text: "Controls the lights, sensors and other smart devices in your home.", Site: "https://www.home-assistant.io/",
		Note: "Devices that have to be found on your network by themselves may need to be added by address.",
		Web:  "web", Ports: []Port{port("web", "Port", 8123, 8123, "tcp")},
		Services: []Service{{Image: "ghcr.io/home-assistant/home-assistant:stable", Env: map[string]string{"TZ": "{tz}"}, Volumes: []Volume{{Dir: "config", Path: "/config"}}}}},
	{ID: "ollama", Name: "Ollama", Category: "AI", Text: "Runs AI models on your own server.", Site: "https://ollama.com/library",
		Note:    "Download a model by typing, for example: pull llama3.2 – then install Open WebUI to chat with it.",
		Command: []string{"ollama"}, Hint: "Such as: pull llama3.2 – or: list",
		Ports:    []Port{port("api", "Port", 11434, 11434, "tcp")},
		Services: []Service{{Image: "ollama/ollama:latest", GPU: true, Volumes: []Volume{{Dir: "models", Path: "/root/.ollama"}}}}},
	{ID: "open-webui", Name: "Open WebUI", Category: "AI", Text: "A chat page for the models in Ollama.", Site: "https://openwebui.com/", Note: "Install Ollama too. They find each other by themselves.",
		Web: "web", Ports: []Port{port("web", "Port", 8080, 3080, "tcp")},
		Services: []Service{{Image: "ghcr.io/open-webui/open-webui:main", Env: map[string]string{"OLLAMA_BASE_URL": "http://ollama:11434"}, Volumes: []Volume{{Dir: "data", Path: "/app/backend/data"}}}}},
	{ID: "mysql", Name: "MySQL", Category: "Databases", Text: "The database behind many websites.", Site: "https://www.mysql.com/",
		Note: "Programs on this server connect to 127.0.0.1 with the port below. In Adminer, the server is called mysql and the user root.",
		Fields: []Field{
			{Key: "password", Label: "Password of the user root", Hint: "Empty = make up a strong one.", Type: "password", Random: true, Fixed: true},
			{Key: "database", Label: "Create a database", Hint: "Its name. Empty = none.", Type: "text", Fixed: true},
		},
		Ports: []Port{port("db", "Port", 3306, 3306, "tcp")},
		Services: []Service{{Image: "mysql:8.4", Volumes: []Volume{{Dir: "data", Path: "/var/lib/mysql"}},
			Env: map[string]string{"MYSQL_ROOT_PASSWORD": "{password}", "MYSQL_DATABASE": "{database}", "TZ": "{tz}"}}}},
	{ID: "postgres", Name: "PostgreSQL", Category: "Databases", Text: "A powerful database for websites and programs.", Site: "https://www.postgresql.org/",
		Note:   "Programs on this server connect to 127.0.0.1 with the port below. In Adminer, the server is called postgres and the user postgres.",
		Fields: []Field{{Key: "password", Label: "Password of the user postgres", Hint: "Empty = make up a strong one.", Type: "password", Random: true, Fixed: true}},
		Ports:  []Port{port("db", "Port", 5432, 5432, "tcp")},
		Services: []Service{{Image: "postgres:17", Volumes: []Volume{{Dir: "data", Path: "/var/lib/postgresql/data"}},
			Env: map[string]string{"POSTGRES_PASSWORD": "{password}", "TZ": "{tz}"}}}},
	{ID: "adminer", Name: "Adminer", Category: "Databases", Text: "Looks into your databases and changes them, in the browser.", Site: "https://www.adminer.org/",
		Note: "For a database from Fast installs, the server is called mysql or postgres.",
		Web:  "web", Ports: []Port{port("web", "Port", 8080, 8081, "tcp")},
		// The image wants IPv6, which not every server has.
		Services: []Service{{Image: "adminer:latest", Args: []string{"php", "-S", "0.0.0.0:8080", "-t", "/var/www/html"}}}},
	{ID: "filebrowser", Name: "File Browser", Category: "Files", Text: "Uploads and manages the files in your media folder.", Site: "https://filebrowser.org/",
		Note: "Sign in as admin. The first password is in the log below; change it afterwards.",
		Web:  "web", Ports: []Port{port("web", "Port", 80, 8082, "tcp")},
		Services: []Service{{Image: "filebrowser/filebrowser:latest", Volumes: []Volume{{Dir: "/media", Path: "/srv", UID: 1000}, {Dir: "database", Path: "/database", UID: 1000}, {Dir: "config", Path: "/config", UID: 1000}}}}},
	{ID: "syncthing", Name: "Syncthing", Category: "Files", Text: "Keeps folders the same on all your devices.", Site: "https://syncthing.net/", Note: "Your synced folders are in /var/syncthing.",
		Web: "web", Ports: []Port{port("web", "Port", 8384, 8384, "tcp"), port("sync", "Port for syncing", 22000, 22000, "tcp")},
		Services: []Service{{Image: "syncthing/syncthing:latest", Volumes: []Volume{{Dir: "data", Path: "/var/syncthing", UID: 1000}}}}},
	{ID: "gitea", Name: "Gitea", Category: "Development", Text: "Your own place for Git repositories.", Site: "https://about.gitea.com/", Note: "The first page asks for a few settings; you can keep them.",
		Web: "web", Ports: []Port{port("web", "Port", 3000, 3030, "tcp"), port("ssh", "Port for Git over SSH", 22, 2223, "tcp")},
		Services: []Service{{Image: "gitea/gitea:latest", Volumes: []Volume{{Dir: "data", Path: "/data"}}}}},
	{ID: "uptime-kuma", Name: "Uptime Kuma", Category: "Network", Text: "Watches your websites and tells you when one is down.", Site: "https://uptimekuma.org/",
		Web: "web", Ports: []Port{port("web", "Port", 3001, 3031, "tcp")},
		Services: []Service{{Image: "louislam/uptime-kuma:2", Volumes: []Volume{{Dir: "data", Path: "/app/data"}}}}},
}

func find(id string) *App {
	for i := range Catalog {
		if Catalog[i].ID == id {
			return &Catalog[i]
		}
	}
	return nil
}
