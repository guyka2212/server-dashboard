# How to make your own apps

You can turn any commands into an app with its own icon on the ServerDash home screen.
ServerDash calls this a **shortcut**. For example, this starts a website:

```sh
cd /home/guy/project1
npm start
```

## Make one on the website

1. Open ServerDash and click **New shortcut** on the home screen.
2. **Name**: what is written under the icon, such as `Project 1`. At most 30 characters.
3. **Commands**: the same as you would type in a terminal, one on each line.
4. **Port of its web page**: only if your commands start a website. For a website you open
   with `http://localhost:3000`, write `3000`.
5. **Your account on the server**: the username and password you use for SSH. This is not
   your ServerDash user. The commands run as this account. The password is only checked and
   never saved.
6. Click **Save**. The icon is on the home screen.

### Without an SSH password

In a GitHub Codespace, and on servers where you sign in with a key, there is no password to
type. Then choose the account once on the server:

```sh
sudo serverdash config shortcuts_user guy
sudo serverdash restart
```

Write your own account instead of `guy`; in a Codespace it is usually `codespace` (the
command `whoami` shows it). The website does not ask for it any more. Keep in mind that
everyone who knows your ServerDash password can then run any command as this account.

## Make one on the server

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

## Use it

- **Click the icon** to run the commands. A window shows what they print.
- Click it again while it runs: with a port, the web page opens in a window. Without one,
  you see the output.
- **Stop**, **Edit** and **Delete** are in the app **Shortcuts**. Deleting a shortcut never
  deletes your files.
- What you started keeps running when you close the browser, and when ServerDash restarts
  or updates. After a restart of the *server*, click the icon again.
- The program also appears in **Running apps**, where you can limit its CPU and RAM.

## Examples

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

## Good to know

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

## It does not work

| What you see | What to do |
|---|---|
| "SSH refused the sign-in" | Check the username and password, or see [Without an SSH password](#without-an-ssh-password) |
| "No SSH server answers on this port" | Install one (`sudo apt install openssh-server`), or make the shortcut on the server |
| `command not found` | Write the full path of the program; `which npm` shows it in a terminal |
| "Not ready yet" in the window | The website is still starting, or the port is wrong. The output often says which port it uses |
| `EADDRINUSE` or "address already in use" | The program already runs somewhere else. Stop it in the terminal where you started it |
| The window stays empty | Click **New tab** once and accept the certificate there |
