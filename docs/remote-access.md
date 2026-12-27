# Use cs from another Mac (`cs remote`)

cs, Claude, the repos and the agents run on one Mac that stays on (the **home Mac**, e.g. a Mac mini). `cs remote <home Mac>` on any other Mac shows that same cs, from any network. Agents keep running when the window closes or the internet drops.

## Set up once

**Home Mac**

1. Install Tailscale and sign in: <https://tailscale.com/download>. It is a private network between your own devices: works from any Wi-Fi or phone hotspot, and opens nothing to the public internet. Do not forward port 22 on the router.
2. System Settings → General → Sharing → **Remote Login** on, only for your user.
3. System Settings → Energy: **Prevent automatic sleeping when the display is off** on, **Start up automatically after a power failure** on.
4. Log in on its desktop after every restart. Claude's login is in the keychain, which opens only with a desktop login. With FileVault on, the Mac waits for the password after a restart and can't be reached until someone types it.
5. In the Tailscale admin page, consider **Disable key expiry** for the home Mac, or it drops off the network when its key runs out.
6. It needs what this Mac has: this repo at `~/coding-line/claude-squad`, the launcher `~/.local/bin/cs`, Go, tmux, gh, gai, a logged-in `claude`, and the project folders.

**The Mac you carry**

1. Install Tailscale, same account.
2. This repo, Go and `~/.local/bin/cs` (no Claude login or project folders needed).
3. `ssh-copy-id <user>@<home Mac>` once, so it never asks for a password. The name is the one Tailscale shows.
4. `cs remote check <user>@<home Mac>`: says which step is still missing.
5. `cs remote <user>@<home Mac>`. After that just `cs remote`.

**Moving from one Mac to another:** run the issue runner and WhatsApp on one Mac only, or both pick up the same issues and answer the same chats. On the old Mac: quit cs, then `launchctl bootout gui/$(id -u)/dev.claudesquad.issues` and remove `~/Library/LaunchAgents/dev.claudesquad.issues.plist`. On the home Mac: `cs --install-issues-daemon`.

## Using it

| You do | What happens |
|---|---|
| Ctrl+V with an image copied, or drop an image/PDF on the window | The file goes to the home Mac, Claude gets `[Image #1]` |
| Drag to copy, click a `!` command, copy a tile | On the clipboard of both Macs |
| Click an image or a sent file | Opens in the browser of the Mac you sit at |
| Click a text file | A copy opens in your editor. Edits are not sent back |
| Click an https link | Opens in the browser of the Mac you sit at |
| Add a project | Type the folder's path on the home Mac |
| Close the window | cs stays open there; `cs remote` comes back to it |
| `q` | Quits cs there. Agents keep running |
| Internet drops | Noticed in about 20 seconds, then it reconnects by itself |

On the home Mac, `cs` joins the same screen while it is open for others (`cs remote here` always does). If cs is already open there in an ordinary window, `cs remote` asks to move it.

**Stays on the home Mac:** Claude in Chrome, notifications, hold-Space voice, folders in Finder, Google Calendar sign-in. Use Screen Sharing over Tailscale for those.

**Phone or iPad:** any ssh app: `~/.local/bin/cs remote here`. No pasted images, copy or open that way. Claude's own Remote Control is better there.

## How it works

- `remote/serve.go`: cs runs in a tmux server of its own (`tmux -L cs-screen`), started through launchd so it belongs to the desktop login. A process started by ssh can't read the keychain.
- `remote/client.go`: ssh in a pty with one shared connection. Reconnects on ssh's exit code 255. `remote/input.go` finds pasted images in the keys.
- `remote/link.go`: a second ssh channel (`remote-agent`) carries copy and open. cs finds it by a socket in `~/.claude-squad/remote/`; none there = act on this Mac. With two Macs connected, the last one to connect gets them.
- The Mac you sit at only copies text, opens https links, and opens files it fetched itself (images, PDFs, or as text). It never runs anything it was sent.
- Pasted images: `~/.claude-squad/remote-paste/`, removed after 7 days. Fetched files: `~/.claude-squad/remote-files/` on the Mac you carry.

## Testing it on one Mac

Run a private `sshd -f <conf>` on 127.0.0.1 with its own keys, put a wrapper `ssh -F <config>` first on the PATH, and set `CS_REMOTE_CMD="exec env CLAUDE_SQUAD_HOME=<tmp> TMUX_TMPDIR=<tmp> <cs binary>"`. Put fake `pbcopy`, `open` and `osascript` on each side's PATH: both sides share one real clipboard, so a real one passes even when nothing was sent.
