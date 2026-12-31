# ServerDash

A dashboard for Linux and Windows servers. It runs as one small program with
nothing else to install, and you open it in your browser.

- **CPU** – all cores together, and every core separately
- **RAM** and **GPU** – usage now and over the last five minutes
- **My apps** – the websites, databases, containers and services *you* run, without
  the operating system's own programs. "Everything" shows the rest.
- **Limits** – choose how much CPU, RAM and GPU each app may use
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
server and sign in. Run the same command again to update.

Containers and GitHub Codespaces usually have nothing that starts programs by itself.
There ServerDash runs in the background too, but after a restart you have to run
`sudo serverdash start` again. In a Codespace, this line in
`.devcontainer/devcontainer.json` does it for you:

```json
"postStartCommand": "sudo serverdash start"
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

or start it with `-listen 0.0.0.0:8787` (on Linux, end the command above with
`| sh -s -- -listen 0.0.0.0:8787`). It then uses HTTPS with a certificate
it made itself, so your browser shows a warning the first time. Use `-tls-cert`
and `-tls-key` for your own certificate. Allow the port in your firewall only for
people you trust: whoever signs in can slow down or stop your apps.

### Other commands

On Windows, write `& "$env:ProgramFiles\ServerDash\serverdash.exe"` instead of `serverdash`.

| Command | What it does |
|---|---|
| `serverdash start` | run in the background, and whenever the server starts; add options to change them |
| `serverdash stop` | stop it until the next start of the server |
| `serverdash set-user` | choose a new username and password |
| `serverdash uninstall` | remove the program; settings are kept, and so are active limits, so remove those first |
| `serverdash licenses` | show the licenses |
| `serverdash -h` | show all options |

## Terminal

Press **Terminal** and sign in with the username and password you use for SSH on the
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
therefore *watches* it: when an app stays above its limit for 10 seconds, you get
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

After changing dependencies, run `scripts/notices.sh`. Only add dependencies with a
license that fits the MIT License, such as MIT, BSD or Apache 2.0.

## License

[MIT](LICENSE). The programs include other open source software; see
[THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
