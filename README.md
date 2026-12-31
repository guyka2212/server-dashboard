# ServerDash

A dashboard for Linux and Windows servers. It runs as one small program with
nothing else to install, and you open it in your browser.

**[Website with a live demo](https://guyka2212.github.io/server-dashboard/)**

- **CPU** – all cores together, and every core separately
- **RAM** and **GPU** – usage now and over the last minutes
- **My apps** – the websites, databases, containers and services *you* run, without
  the operating system's own programs. "Everything" shows the rest.
- **Limits** – choose how much CPU, RAM and GPU each app may use
- **Fast installs** – install and run Minecraft, Jellyfin, Plex, Immich, Home Assistant,
  MySQL, Ollama, playit.gg, Cloudflare Tunnel and more with one click
- **Browser** – a real browser that runs on your server, for opening your apps and
  `localhost` sites from anywhere
- **Apps in windows** – everything opens in small windows inside the dashboard
- **Your own apps** – add your own apps to Fast installs, tools that extend ServerDash, and
  shortcuts that run your commands
- **Terminal** – run commands on the server from the browser, over SSH

## Install

**Linux**:

```sh
curl -fsSL https://raw.githubusercontent.com/guyka2212/server-dashboard/main/install.sh | sh
```

**Windows** (in PowerShell opened with "Run as administrator"):

```powershell
curl.exe -fsSL https://raw.githubusercontent.com/guyka2212/server-dashboard/main/install.ps1 -o serverdash-install.ps1
powershell -ExecutionPolicy Bypass -File serverdash-install.ps1
```

The installer asks you to create your ServerDash user: a username and a password.
They are stored only on your server, the password as a salted hash. ServerDash then
runs in the background and starts with the server. Open <http://127.0.0.1:8787> on the
server and sign in.

To update later, run `sudo serverdash update`.

Containers and GitHub Codespaces usually have nothing that starts programs by itself.
There ServerDash runs in the background too, but after a restart you have to run
`sudo serverdash start` again. In a Codespace, this line in
`.devcontainer/devcontainer.json` does it for you:

```json
"postStartCommand": "sudo serverdash start -at-boot"
```

You can also download a program from the
[releases](https://github.com/guyka2212/server-dashboard/releases), or build it with
[Go](https://go.dev/dl/) and `./scripts/build.sh`, and then run `serverdash start`.
To only try it in the current terminal, use `run` instead of `start`.

### Open it from another computer

By default only the server itself can open the dashboard. Either use an SSH tunnel:

```sh
ssh -L 8787:127.0.0.1:8787 you@your-server
```

or run `sudo serverdash restart -listen 0.0.0.0:8787`, which saves the address in
`config.conf`. It then uses HTTPS with a certificate
it made itself, so your browser shows a warning the first time. Set `tls_cert`
and `tls_key` in `config.conf` for your own certificate. Allow the port in your firewall only for
people you trust: whoever signs in can install, slow down or stop your apps.

The windows of installed apps use the ports from 8800 on, one for each app. Allow these
as well, or add them to the tunnel: `-L 8800:127.0.0.1:8800`.

## Fast installs

Open **Fast installs**, choose an app and press **Install**. Its icon then appears on the
home screen; click it to open the app in a window.

| | |
|---|---|
| Games | Minecraft Java, Minecraft Bedrock |
| Media | Jellyfin, Plex, Immich |
| Network | playit.gg, Cloudflare Tunnel (cloudflared), Uptime Kuma |
| Home and AI | Home Assistant, Ollama, Open WebUI |
| Databases | MySQL, PostgreSQL, Adminer |
| Files and development | File Browser, Syncthing, Gitea |

- The apps run in [Docker](https://www.docker.com/). If it is missing, ServerDash offers to
  install it on Linux. On Windows, install Docker Desktop with Linux containers yourself.
- The page of an app goes through ServerDash and needs your ServerDash sign-in. Other
  devices can only connect directly if you allow it in the settings of the app. Docker
  then opens the port even if a firewall such as ufw is on.
- Each app has settings, a log, updates and an uninstall button. Uninstalling keeps the
  files unless you choose to delete them.
- Files are in `/srv/serverdash/APP`. Jellyfin, Plex and File Browser share
  `/srv/serverdash/media`.
- With the certificate ServerDash made itself, a window may stay empty until you open the
  app once with **New tab** and accept the certificate there.
- In a GitHub Codespace the apps open in the [browser](#browser) of the dashboard, or in a
  new tab until you have installed it.

## Browser

Click **Browser** on the home screen, and once on **Install the browser**. It needs Docker
and about 1 GB. Its first page shows your installed apps, tools and shortcuts; click one, or
type an address such as `localhost:3000`.

- It is Chromium, running on your server. The dashboard shows its picture and sends your
  mouse and keyboard to it. So `localhost` is the server, and apps need no open ports
  or tunnels of their own.
- It has no sound, and cannot upload or download files. **Open outside** opens an app in your
  own browser for that.
- You stay signed in to your apps. It stops two minutes after you close it, and gets a newer
  Chromium by itself every two weeks.
- Whoever signs in to ServerDash can open everything there that the server itself can, also
  pages that are not reachable from outside. `browser = false` in `config.conf` switches it off.
- To remove it: `docker rm -f serverdash-browser; docker rmi serverdash-browser; docker volume rm serverdash-browser`

## Make your own apps

There are three ways to add something of your own to ServerDash:

- **Shortcut** – an icon that runs your commands, such as `cd /home/guy/project1` and
  `npm start`. Click **New shortcut** on the website.
- **App** – appears in Fast installs and is installed like the others there. Start one with
  `sudo serverdash app new "My app"`.
- **Tool** – a page of your own that extends ServerDash. It can show what ServerDash knows
  about the server and run commands. Start one with `sudo serverdash app new-tool "My tool"`.

**[How to make your own apps](HOWTOMAKEYOUROWNAPPS.md)** explains all three step by step.

## Settings

Everything can be set in one file with explanations in it:

- Linux: `/etc/serverdash/config.conf`
- Windows: `C:\ProgramData\ServerDash\config.conf`

```sh
sudo nano /etc/serverdash/config.conf
sudo serverdash restart
```

Or change one setting without opening the file:

```sh
sudo serverdash config title "My server"
sudo serverdash restart
```

If there is a mistake in the file, `restart` tells you the line and leaves the
running dashboard alone.

| Setting | Default | What it does |
|---|---|---|
| `turn_on_start` | `true` | turn on by itself whenever the server starts |
| `listen` | `127.0.0.1:8787` | address and port; `0.0.0.0:8787` allows other computers |
| `https` | `auto` | `auto`, `true` or `false` |
| `tls_cert`, `tls_key` | | your own certificate |
| `title` | `ServerDash` | name at the top of the page |
| `refresh_seconds` | `2` | time between two measurements |
| `history_minutes` | `5` | how far back the charts go |
| `hide`, `show` | | apps that never or always belong to "My apps" |
| `allow_limits` | `true` | `false` makes the page read-only for limits |
| `gpu` | `true` | look for graphics cards |
| `gpu_limit_seconds` | `10` | how long an app may exceed its GPU limit |
| `session_hours` | `12` | how long you stay signed in |
| `max_login_attempts`, `login_block_minutes` | `5`, `1` | protection against guessing the password |
| `shortcuts` | `true` | `false` = no shortcuts |
| `shortcuts_user` | | account that runs shortcuts made on the website, without an SSH sign-in |
| `own_apps` | `true` | `false` = ignore the apps and tools you made yourself |
| `fast_installs` | `true` | `false` = the page cannot install apps |
| `browser` | `true` | `false` = no built-in browser |
| `installs_dir` | `/srv/serverdash` | where installed apps keep their files |
| `installs_port` | `8800` | first port for the windows of apps, tools and shortcuts |
| `terminal` | `true` | the SSH terminal |
| `ssh_port` | `22` | the port the terminal suggests |

## Commands

On Windows, write `& "$env:ProgramFiles\ServerDash\serverdash.exe"` instead of `serverdash`.

| Command | What it does |
|---|---|
| `serverdash start` | run in the background, and whenever the server starts unless `turn_on_start` is `false` |
| `serverdash restart` | restart it, for example after changing `config.conf` |
| `serverdash update` | install the newest version; settings are kept |
| `serverdash config` | show and check the settings |
| `serverdash config NAME VALUE` | change one setting |
| `serverdash stop` | stop it until the next start of the server |
| `serverdash id list` | show the ports in use and their IDs |
| `serverdash id set ID NAME` | choose the name the website shows for that port, at most 30 characters |
| `serverdash shortcut add NAME` | make a shortcut; it asks for the commands |
| `serverdash shortcut list` | show the shortcuts |
| `serverdash shortcut remove NAME` | delete a shortcut |
| `serverdash app new NAME` | start an app of your own for Fast installs |
| `serverdash app new-tool NAME` | start a tool that extends ServerDash |
| `serverdash app list` | show your own apps, and mistakes in them |
| `serverdash set-user` | choose a new username and password |
| `serverdash uninstall` | remove the program; settings are kept, and so are active limits, so remove those first |
| `serverdash licenses` | show the licenses |
| `serverdash -h` | show all options |

### Your own names for apps

```sh
sudo serverdash id list
sudo serverdash id set 1 My web shop
```

The app **IDs and ports** on the website shows the same list.

Every port gets its ID once and keeps it, so a program on the same port always has the
same ID and name. The website shows a new name after a few seconds, in
the list of ports and under "Type" in the list of apps. `sudo serverdash id set 1 ""` brings the original name back. If an
app uses several ports, the name you set last is shown.

## Terminal

Open **Terminal** and sign in with the username and password you use for SSH on the
server. This is a different account from your ServerDash user, and what you may do is
what that account may do. The SSH password is used once and never saved.

ServerDash only connects to the SSH server on the same machine, so one has to run
there and accept passwords. On Windows, install it like this:

```powershell
Add-WindowsCapability -Online -Name OpenSSH.Server~~~~0.0.1.0
Set-Service sshd -StartupType Automatic
Start-Service sshd
```

Signing out of ServerDash also closes its terminals.

## How limits work

Limits are kept after a restart. CPU limits are a percentage of the whole server:
25% on a server with 8 cores is as much as 2 cores.

| App | CPU and RAM are limited with |
|---|---|
| systemd service | `systemctl set-property` |
| Docker or Podman container | `docker update` / `podman update` |
| any other Linux process | its own control group (cgroup v1 or v2) |
| Windows service or process | a Job Object |

**CPU:** the app becomes slower, nothing else happens.

**RAM:** Linux ends the processes of an app that goes over its limit (after using
swap, if there is any). Windows refuses to give it more memory, and most apps then
fail. Leave some headroom, above all for databases. For plain Linux processes,
memory they already had before you set the limit is not counted until they restart.

**GPU:** no operating system can slow down a single app on the GPU. ServerDash
therefore *watches* it: when an app stays above its limit for 10 seconds (`gpu_limit_seconds`), you get
a message or, if you chose that, the app is stopped. On NVIDIA cards you can also
limit the power of the whole card.

### What is supported

- GPU usage: NVIDIA on Linux and Windows; AMD on Linux, for the whole card only;
  all brands on Windows.
- Containers are recognised on Linux. Kubernetes containers are shown but have to
  be limited in Kubernetes.
- Per-user systemd services (`systemctl --user`) are shown but cannot be limited.
- Parts of the operating system that could lock up the server cannot be limited.

## Releases

Every change on the `main` branch that passes the tests becomes a new release, which
is what the install commands download.

## Development

```sh
go test ./...
sudo SERVERDASH_INTEGRATION=1 go test ./internal/limits   # limits real processes
```

The website is in `website`. `go run ./website _site` builds it into the folder `_site`; it uses the pages of
the program itself for the demo. Changes in `website` alone do not make a new release.

After changing dependencies, run `scripts/notices.sh`. Only add dependencies with a
license that fits the MIT License, such as MIT, BSD or Apache 2.0.

## License

[MIT](LICENSE). The programs include other open source software; see
[THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
