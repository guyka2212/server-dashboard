# ServerDash

A dashboard for Linux and Windows servers. It runs as one small program with
nothing else to install, and you open it in your browser.

- **CPU** – all cores together, and every core separately
- **RAM** and **GPU** – usage now and over the last five minutes
- **My apps** – the websites, databases, containers and services *you* run, without
  the operating system's own programs. "Everything" shows the rest.
- **Limits** – choose how much CPU, RAM and GPU each app may use

## Install

Build it with [Go](https://go.dev/dl/), or download the `serverdash` artifact of
the latest CI run on GitHub:

```sh
./scripts/build.sh        # programs for Linux and Windows end up in dist/
```

**Linux** (needs systemd):

```sh
sudo ./serverdash-linux-amd64 install
```

**Windows** (in a terminal opened with "Run as administrator"):

```powershell
.\serverdash-windows-amd64.exe install
```

This installs a service that starts with the server and prints your password.
Then open <http://127.0.0.1:8787> on the server.

To only try it, use `run` instead of `install`.

### Open it from another computer

By default only the server itself can open the dashboard. Either use an SSH tunnel:

```sh
ssh -L 8787:127.0.0.1:8787 you@your-server
```

or install it with `-listen 0.0.0.0:8787`. It then uses HTTPS with a certificate
it made itself, so your browser shows a warning the first time. Use `-tls-cert`
and `-tls-key` for your own certificate. Allow the port in your firewall only for
people you trust: whoever has the password can slow down or stop your apps.

### Other commands

| Command | What it does |
|---|---|
| `serverdash set-password` | choose a new password |
| `serverdash uninstall` | remove the service; settings are kept, and so are active limits, so remove those first |
| `serverdash licenses` | show the licenses |
| `serverdash -h` | show all options |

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
