# How to make your own apps

There are three ways to add something of your own to ServerDash:

| | What it is | Where it appears |
|---|---|---|
| [**App**](#make-an-app-for-fast-installs) | Any program that runs with Docker, such as Nextcloud or your own website | in **Fast installs**, with Install, Update and settings like the others |
| [**Tool**](#make-a-tool-that-extends-serverdash) | A page of your own that extends ServerDash: it can show CPU, RAM and apps, set limits and run commands | on the home screen |
| [**Shortcut**](#make-a-shortcut-to-your-commands) | An icon that runs your commands, such as `npm start` | on the home screen |

Apps and tools are folders with a file called `app.json`. They are in:

- Linux: `/etc/serverdash/my-apps`
- Windows: `C:\ProgramData\ServerDash\my-apps`

ServerDash sees new folders and changes by itself after a few seconds. You do not have to
restart it.

## Make an app for Fast installs

Fast installs needs Docker. If it is not installed yet, open **Fast installs** and click
**Install Docker**.

### 1. Start it

```sh
sudo serverdash app new "My app"
```

This makes the folder `/etc/serverdash/my-apps/my-app` with an app that already works:

```
my-app
├── app.json          name, ports, settings
├── Dockerfile        how to build it
└── site/index.html   its page
```

Open **Fast installs** on the website. **My app** is there. Click **Install**, then **Open**.

### 2. Make it yours

Change the files with an editor, for example:

```sh
sudo nano /etc/serverdash/my-apps/my-app/app.json
```

To use the new version, open the settings of the app on the website and click **Update**.

There are two kinds of apps:

- **`"image"`**: a program that somebody has already made for Docker. Look for it on
  [Docker Hub](https://hub.docker.com/). You only need `app.json`.
- **`"build"`**: your own code. A `Dockerfile` says how to build it.

### Example: a ready-made image with a database

`/etc/serverdash/my-apps/nextcloud/app.json`

```json
{
  "name": "Nextcloud",
  "text": "Your own cloud for files, calendars and contacts.",
  "category": "Files",
  "site": "https://nextcloud.com/",
  "note": "The first start takes a minute. Sign in with the name and password you chose.",
  "image": "nextcloud:latest",
  "env": {
    "POSTGRES_HOST": "database",
    "POSTGRES_DB": "nextcloud",
    "POSTGRES_USER": "nextcloud",
    "POSTGRES_PASSWORD": "{db_password}",
    "NEXTCLOUD_ADMIN_USER": "{admin}",
    "NEXTCLOUD_ADMIN_PASSWORD": "{password}",
    "NEXTCLOUD_TRUSTED_DOMAINS": "*"
  },
  "folders": [
    { "name": "html", "in": "/var/www/html" }
  ],
  "ports": [
    { "key": "web", "label": "Port", "container": 80, "server": 8085 }
  ],
  "page": "web",
  "fields": [
    { "key": "admin", "label": "Your username", "default": "admin", "required": true, "fixed": true },
    { "key": "password", "label": "Your password", "type": "password", "required": true, "fixed": true },
    { "key": "db_password", "label": "Database password", "type": "password", "random": true, "fixed": true }
  ],
  "services": [
    {
      "service": "database",
      "image": "postgres:17",
      "env": {
        "POSTGRES_DB": "nextcloud",
        "POSTGRES_USER": "nextcloud",
        "POSTGRES_PASSWORD": "{db_password}"
      },
      "folders": [
        { "name": "database", "in": "/var/lib/postgresql/data" }
      ]
    }
  ]
}
```

- **`fields`** are the questions in the installation form. `{admin}` in `env` is replaced
  with the answer to the field `admin`.
- **`services`** are more containers that belong to the app. The app reaches them by their
  name; here the database is at `database`.
- **`folders`** are kept when the app is updated. Everything else in a container is lost then.

### Example: your own code

Three files in `/etc/serverdash/my-apps/guestbook`:

`app.json`

```json
{
  "name": "Guestbook",
  "text": "Visitors leave a message.",
  "build": ".",
  "env": { "TITLE": "{title}" },
  "folders": [{ "name": "data", "in": "/data" }],
  "ports": [{ "key": "web", "label": "Port", "container": 3000, "server": 8091 }],
  "page": "web",
  "fields": [{ "key": "title", "label": "Title of the page", "default": "My guestbook" }]
}
```

`Dockerfile`

```dockerfile
FROM node:24-alpine
WORKDIR /app
COPY . .
CMD ["node", "index.js"]
```

`index.js`

```js
const http = require("http"), fs = require("fs");
const file = "/data/messages.txt";
http.createServer((req, res) => {
  const text = new URL(req.url, "http://x").searchParams.get("text");
  if (text) fs.appendFileSync(file, text.slice(0, 200) + "\n");
  const all = fs.existsSync(file) ? fs.readFileSync(file, "utf8") : "";
  const safe = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;");
  res.setHeader("Content-Type", "text/html; charset=utf-8");
  res.end(`<h1>${safe(process.env.TITLE)}</h1><form><input name="text"><button>Send</button></form><pre>${safe(all)}</pre>`);
}).listen(3000, () => console.log("The guestbook is ready"));
```

### Add a logo

Put a `logo.svg` or `logo.png` into the folder of the app or tool. A square picture looks best.
Without one, the icon is the first letter of the name.

### Everything in app.json

Only `name` and one of `image` or `build` are needed.

| Setting | What it does |
|---|---|
| `name` | Name of the app, at most 30 characters |
| `text` | One sentence about it |
| `category` | Where it is in Fast installs, such as `Games`, `Media` or `Files`. Empty = `My apps` |
| `site` | Link to its website |
| `note` | What to do after the installation |
| `image` | Ready-made image, such as `nginx:alpine` |
| `build` | Folder with your `Dockerfile`; `"."` is the folder of the app |
| `args` | Command to run in the container, as a list: `["npm", "start"]` |
| `env` | Environment variables. `{key}` is replaced with a field, `{tz}` with the time zone |
| `folders` | Folders to keep, see below |
| `ports` | Ports to open, see below |
| `page` | The `key` of the port with the web page. The app then opens in a window |
| `path` | Where the page is, if not at `/` |
| `fields` | Questions in the installation form, see below |
| `services` | More containers. Each has a name in `service`, and can use `image`, `build`, `args`, `env`, `folders`, `gpu` and `shm` |
| `console` | Adds a box for commands. What you type is added to this list and run in the container, such as `["rcon-cli"]` |
| `console_hint` | Text in that empty box |
| `public` | `true` = suggest opening the ports to other devices |
| `gpu` | `true` = use an NVIDIA card if there is one |
| `shm` | Size of the shared memory, such as `128m`. Some databases need it |
| `host_network` | `true` = use the network of the server directly. Then leave out `ports` and `page` |

**`folders`** – each one needs `in`, the full path inside the container, and one of these:

| Setting | What it does |
|---|---|
| `"name": "data"` | a folder of this app. Choose any name |
| `"media": true` | the media folder that Jellyfin, Plex and File Browser share |
| `"server": "/home/guy/photos"` | any folder of the server that already exists |

Add `"read_only": true` if the app must not change it, and `"owner": 1000` if the program in the
container runs as this user and may not write to its folder otherwise.

**`ports`**

| Setting | What it does |
|---|---|
| `key` | A short name you choose, such as `web` |
| `label` | Text in the form |
| `container` | The port the program uses inside the container |
| `server` | Suggestion for the port on the server. The user can change it |
| `protocol` | `tcp` (if you leave it out) or `udp` |

**`fields`**

| Setting | What it does |
|---|---|
| `key` | The name to use in `env`: small letters, digits and `_` |
| `label`, `hint` | The question, and a small text below it |
| `type` | `text`, `password`, `number`, `select` or `check` (gives `true` or `false`) |
| `default` | Suggested answer, always in quotes, such as `"20"` |
| `options` | The choices of a `select`: `["easy", "hard"]` |
| `min`, `max` | Needed for a `number` |
| `required` | `true` = must not be empty |
| `fixed` | `true` = cannot be changed after the installation |
| `random` | `true` = make up a strong `password` if it is left empty |

## Make a tool that extends ServerDash

A tool is a web page of your own inside ServerDash. It does not need Docker.

### 1. Start it

```sh
sudo serverdash app new-tool "My tool"
```

This makes `/etc/serverdash/my-apps/my-tool` with a tool that already works. Its icon appears on
the home screen after a few seconds:

```
my-tool
├── app.json         name, permissions, commands
└── web/index.html   the page
```

### 2. Make it yours

Change the page `web/index.html`, then close and open the window to see it. You can add more
files to the folder `web`, such as scripts and pictures.

`app.json` says what the page may do:

```json
{
  "name": "My tool",
  "text": "What this tool does, in one sentence.",
  "permissions": ["status"],
  "user": "guy",
  "commands": {
    "disk": ["df", "-h", "/"]
  }
}
```

| Setting | What it does |
|---|---|
| `name`, `text` | Name and one sentence about it |
| `permissions` | What the page may use: `"status"`, `"limits"`, `"shortcuts"` |
| `commands` | Commands the page may run. Each has a name and is a list: the program, then its options |
| `user` | The account of this server that runs the commands. Needed on Linux if there are commands |

### Use ServerDash in the page

Add these two lines to your page. The first gives it the dark look of ServerDash, the second one
the functions below.

```html
<link rel="stylesheet" href="/.serverdash/tool.css">
<script src="/.serverdash/tool.js"></script>
```

| Function | What it does | Permission |
|---|---|---|
| `await ServerDash.status()` | CPU, RAM, GPU, apps and ports | `status` |
| `await ServerDash.run("disk")` | runs the command `disk` from `app.json` and returns `{ code, output }` | – |
| `await ServerDash.run("save", text)` | the same, and the command reads `text` as its input | – |
| `await ServerDash.limit(id, limit)` | limits an app | `limits` |
| `await ServerDash.shortcuts()` | the list of shortcuts | `shortcuts` |
| `await ServerDash.startShortcut(id)` | runs a shortcut | `shortcuts` |
| `await ServerDash.stopShortcut(id)` | stops a shortcut | `shortcuts` |

If something goes wrong, they throw an error with a text you can show.

`status()` returns, among other things:

```js
const s = await ServerDash.status();
s.host.name                       // name of the server
s.cpu.total                       // CPU in percent
s.cpu.cores                       // the same for each core: [12.5, 3.1, …]
s.memory.used, s.memory.total     // RAM in bytes
s.gpus[0]?.utilization            // GPU in percent, null if it is not known
s.apps                            // everything that runs
s.apps[0].id, .name, .running, .mine, .ports, .cpu_percent, .memory_bytes
s.ports                           // [{ id, port, name, open }, …]
```

A limit has one or more of these: `cpu_percent`, `memory_bytes`, `gpu_percent`,
`gpu_memory_bytes`. An empty `{}` removes it. This limits an app to 1 GB of RAM:

```js
await ServerDash.limit(app.id, { memory_bytes: 1024 ** 3 });
```

### Example: a button that restarts nginx

`app.json`

```json
{
  "name": "Website",
  "user": "root",
  "commands": {
    "restart": ["systemctl", "restart", "nginx"]
  }
}
```

`web/index.html`

```html
<!DOCTYPE html>
<meta charset="utf-8">
<link rel="stylesheet" href="/.serverdash/tool.css">
<script src="/.serverdash/tool.js"></script>
<button class="primary" id="go">Restart the website</button>
<p id="answer"></p>
<script>
document.getElementById("go").onclick = async () => {
  const answer = document.getElementById("answer");
  try {
    const r = await ServerDash.run("restart");
    answer.textContent = r.code === 0 ? "Done." : r.output;
  } catch (e) { answer.textContent = e.message; }
};
</script>
```

### Good to know about commands

- They run in the folder of the tool, so your own script in it is
  `["bash", "my-script.sh"]`. On Windows use `["powershell", "-File", "my-script.ps1"]`.
- For several commands or a `|`, use a shell: `["bash", "-c", "ps aux | wc -l"]`.
- They are stopped after 5 minutes. For a program that keeps running, make a shortcut and
  start it from the page.
- The page can choose which command runs, but cannot add options to it. A script that uses the
  input should not run it as a command.
- The page of an **app** can use the same functions, if its `app.json` has `permissions` or
  `commands`.

## Share your app

An app is only a folder, so you can put it in a Git repository. Someone else adds it with:

```sh
sudo git clone https://github.com/NAME/REPOSITORY /etc/serverdash/my-apps/my-app
```

The name of the folder may only have small letters, digits and `-`.

**Only add apps and tools from people you trust.** An app can use any folder of your server, and a
tool can run commands as any account. That is why they can only be added on the server itself and
not on the website. Once a tool is there, everyone who signs in to ServerDash can use its
commands.

## Something is wrong

This shows all your apps and tools, and says where a mistake is:

```sh
sudo serverdash app list
```

Mistakes are also shown at the top of **Fast installs**.

| What you see | What to do |
|---|---|
| The app is not in Fast installs | Run the command above. Tools are on the home screen instead |
| `invalid character` in a line | A comma or a quote is missing or too much there or one line above |
| "The Dockerfile has a problem" | The text after it is from Docker and names the step that failed |
| "Not ready yet" in the window | The app is still starting, or `container` is not the port it uses. The log is in the settings of the app |
| "Problem" below the icon | The program stops again and again. Look at the log |
| A change does nothing | Click **Update** in the settings of the app. For a tool, close and open the window |
| "could not start: … permission denied" | The account in `user` may not run the program or read the folder |

To delete an app of your own, first click **Uninstall** on the website, then delete its folder. To
switch all of this off, run `sudo serverdash config own_apps false` and
`sudo serverdash restart`.

## Make a shortcut to your commands

A shortcut is the easiest way: an icon that runs your commands. For example, this starts a
website:

```sh
cd /home/guy/project1
npm start
```

### Make one on the website

1. Open ServerDash and click **New shortcut** on the home screen.
2. **Name**: what is written under the icon, such as `Project 1`. At most 30 characters.
3. **Commands**: the same as you would type in a terminal, one on each line.
4. **Port of its web page**: only if your commands start a website. For a website you open
   with `http://localhost:3000`, write `3000`.
5. **Your account on the server**: the username and password you use for SSH. This is not
   your ServerDash user. The commands run as this account. The password is only checked and
   never saved.
6. Click **Save**. The icon is on the home screen.

#### Without an SSH password

In a GitHub Codespace, and on servers where you sign in with a key, there is no password to
type. Then choose the account once on the server:

```sh
sudo serverdash config shortcuts_user guy
sudo serverdash restart
```

Write your own account instead of `guy`; in a Codespace it is usually `codespace` (the
command `whoami` shows it). The website does not ask for it any more. Keep in mind that
everyone who knows your ServerDash password can then run any command as this account.

### Make one on the server

```sh
sudo serverdash shortcut add "Project 1"
```

It asks for the commands and the port:

```
Type the commands, one on each line. They run as guy.
Press Enter on an empty line when you are done.
cd /home/guy/project1
npm start

Port of its web page, such as 3000 (Enter = none): 3000

Saved. "Project 1" appears on the website in a few seconds.
```

To run the commands as another account, write `-user` before the name:
`sudo serverdash shortcut -user anna add "Project 1"`.

`sudo serverdash shortcut list` shows all shortcuts, and
`sudo serverdash shortcut remove "Project 1"` deletes one.

### Use it

- **Click the icon** to run the commands. A window shows what they print.
- Click it again while it runs: with a port, the web page opens in a window. Without one,
  you see the output.
- **Stop**, **Edit** and **Delete** are in the app **Shortcuts**. Deleting a shortcut never
  deletes your files.
- What you started keeps running when you close the browser, and when ServerDash restarts
  or updates. After a restart of the *server*, click the icon again.
- The program also appears in **Running apps**, where you can limit its CPU and RAM.

### Examples

A Python website, port `8000`:

```sh
cd /home/guy/myapi
source venv/bin/activate
python3 -m http.server 8000
```

Get the newest version of a project and start it, port `3000`:

```sh
cd /home/guy/project1
git pull
npm install
npm start
```

A backup, without a port:

```sh
mkdir -p ~/backups
tar -czf ~/backups/project1-$(date +%F).tar.gz -C /home/guy project1
echo "The backup is ready"
```

### Good to know

- Start with `cd` and the full path of the folder. Without it, the commands run in the home
  folder of the account.
- If a command fails, the ones after it do not run.
- Nobody can type into the window, so use options that answer questions, such as
  `npm install --yes`. `sudo` only works if it needs no password.
- The last command should be the one that keeps running. Do not write `&` at its end:
  ServerDash would think that the app has finished.
- On Windows the commands are run by PowerShell with the account of ServerDash, which has all
  rights. The website therefore asks for an administrator account.
- To switch shortcuts off, run `sudo serverdash config shortcuts false` and restart.

### It does not work

| What you see | What to do |
|---|---|
| "SSH refused the sign-in" | Check the username and password, or see [Without an SSH password](#without-an-ssh-password) |
| "No SSH server answers on this port" | Install one (`sudo apt install openssh-server`), or make the shortcut on the server |
| `command not found` | Write the full path of the program; `which npm` shows it in a terminal |
| "Not ready yet" in the window | The website is still starting, or the port is wrong. The output often says which port it uses |
| `EADDRINUSE` or "address already in use" | The program already runs somewhere else. Stop it in the terminal where you started it |
| The window stays empty | Click **New tab** once and accept the certificate there |
