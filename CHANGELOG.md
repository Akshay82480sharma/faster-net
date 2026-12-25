# Changelog

What changed in each release. Each version's section becomes its GitHub release notes, so add the
entry here before pushing a version tag.

## [3.1.0] - 2026-12-25

### Changed
- **Faster links now get more of the new connections by default.** In tests with simulated links of different speeds, several
  downloads or uploads at once finished about 1.3 to 3.5 times as fast as with even sharing; with equal links there was
  no difference. If you saved any connection settings before, your mode stays. To share evenly, choose *Settings > Evenly*
  or run `faster-net mode aggregate`.
- **`-mode aggregate` now wins over the saved mode,** like the other modes.
- **The Windows installer starts FasterNet at sign-in** unless you untick it, so downloads and uploads go through it
  without opening it first. An update keeps the choice you made before.
- **The browser extension takes over downloads from 1 MB,** not only from 5 MB. It also tells the site which page
  the download came from, as some sites refuse it otherwise.

### Fixed
- **Windows no longer shows the network as "net-merge".** It remembered the name from an early test build. It now says
  "FasterNet".

## [3.0.1] - 2026-12-24

### Fixed
- **Windows: `faster-net run` in a hidden window now closes when it is turned off.** It waited for Enter, which nobody
  could press, so FasterNet could seem to be running already the next time.
- **`faster-net off` no longer says it failed when it worked.** FasterNet could go on reporting that it was on.
- **Errors go to the script that ran the command,** not to a message box nobody can see.

## [3.0.0] - 2026-12-24

The first FasterNet release.

### Added
- **A new app window** (`faster-net app`) that shows how your connections join into one, with their live speeds, your
  downloads, a speed test, the hotspot and the settings. It follows Windows' light or dark mode.
- **A new logo and icons.**
- **A parallel downloader** (`faster-net download <url>`). It splits a file into parts and fetches them over all
  your connections at once. If one connection stalls, another takes over its part. The site has to allow
  downloading in parts; if it doesn't, the file comes over one connection as usual. A download never replaces a
  file you already have.
- **Pause and resume downloads**, also after closing FasterNet or a crash. Before going on, it checks that the file on
  the server is still the same one. An unfinished file is called `name.fnpart` until it is complete.
- **A browser extension and a clipboard watcher** that hand downloads to FasterNet. The extension passes along
  the site's cookies, so downloads behind a login work too.
- **Several phones at once.** `faster-net tethers` lists the phones connected by USB, and
  `faster-net fix-tethers` gives phones that ended up with the same address one of their own (Windows).
- **Share your combined connection** with other devices through Windows Mobile Hotspot:
  `faster-net hotspot bond`.
- **Games stay on one connection.** Traffic on the ports used by Valorant, CS2 and some other games goes over a
  USB phone if one is plugged in, instead of moving between connections. Choose another adapter with
  `-game-nic`.
- **Blocked games get through.** Some hostels, colleges and offices cut connections to Riot's games and Steam. Choose
  a WireGuard file under *Settings > Games*, or run `faster-net game-tunnel <file.conf>`. Only those games' sign-in goes
  through the tunnel. Matches stay direct for a lower ping, and use the tunnel if nothing answers. With a USB phone, games
  use its line instead, if they answer there. It works with a single connection too.
- **Connection priorities.** `faster-net priority <adapter> always|secondary|backup|never` decides when a
  connection is used, and `faster-net overflow <Mbit/s>` sets the speed at which secondary ones join in.
- **Balancing modes** with `faster-net mode`: `aggregate` shares new connections out evenly, `speed` favours
  the faster links, and `streaming` picks the least busy one.
- **Proxy support.** `-vpn` sends your traffic through a SOCKS5 or HTTPS proxy over all connections, including
  DNS. If the proxy fails, traffic is blocked instead of going out directly; turn that off with
  `-vpn-killswitch=false`. `-warp` uses the Cloudflare WARP app if you have it installed, without that block.

- **A Windows 11 style tray menu in seven languages,** *Game Mode*, *Internet Check* for networks that block `1.1.1.1`,
  your own adapter names, gentler use of iPhone hotspots, speed limits per connection, and the speed beside the icon.

### Changed
- **FasterNet is licensed under the Apache License 2.0.** Code from other projects keeps its own licence, see
  `THIRD-PARTY-LICENSES.txt`.
- **New command:** `faster-net`. Remove earlier test builds first, and don't run two copies at the same time.
- **New connections are now shared out evenly by default.** Use `faster-net mode speed` for the old behaviour,
  where faster links get more.
- **Installs and updates come from FasterNet's own GitHub releases.** There are no Homebrew, apt, dnf, zypper,
  apk or pacman repositories.

### Fixed
- **Merging no longer crashes on private network addresses.** Earlier test builds stopped as soon as an app opened a
  connection to a server in your home, office or campus network that isn't right next to you. Such connections now use
  your normal connection, without the proxy.
- **Downloads and the speed test respect servers that limit connections.** They use fewer connections there instead of
  asking again at once.
- **Downloads can't be saved wrong any more.** If a server sent the whole file, or another part, instead of the part
  asked for, earlier test builds saved it in the wrong place and called the download complete.
- **Cancelled and failed downloads no longer look like finished files.**
- **Downloads really use the adapter they are shown under** while merging is on.
- **One dead adapter no longer makes a download fail** when the others work.
- **A connection set to `never` stays unused**, also when the others are down.
- **An adapter without internet no longer stops `speed` mode** from favouring the faster links.
- **Priorities, overflow, mode and bypass changes apply at once**, without restarting FasterNet.
- **Windows' hotspot setting is put back** when FasterNet closes or is uninstalled. Looking at the hotspot's state no longer
  changes it.
- **The dashboard opens by itself on Linux.**
- **The dashboard shows which connections really have internet.** It used to call all of them "up".
- **Single addresses can go around FasterNet.** `faster-net bypass add 203.0.113.7` used to save them as a site name.
- **The tray menu no longer freezes for a moment** each time Windows is asked about the hotspot.
- **The app window opens at once.** Windows' permission prompt now comes when you press *Start merging*. It used to come
  first, and if you missed it, nothing seemed to happen.
- **FasterNet keeps a log when started from the app**, in `%LOCALAPPDATA%\faster-net\faster-net.log`, and shows a
  message if it can't start. It used to wait unseen instead.
- **The AI model search finds ComfyUI on any computer**, if it is the desktop app or in the usual folders. It only looked
  in one folder that existed on the developer's PC.
- **IPv6 is handled after a pause too** (Windows). Starting again after a pause left it out, so IPv6 traffic went around
  FasterNet.
- **The browser extension no longer loses downloads.** The browser keeps its download until FasterNet has received the
  first part, and carries on if FasterNet is closed or the site refuses it.
- **USB phones are recognised on Linux and macOS too**, so games stay on them there as well. On Windows, built-in Qualcomm
  Wi-Fi and network cards are no longer taken for a phone.
- **The browser bridge says it is FasterNet.** It used to answer as Plexo, so Plexo's own extension no longer hands
  downloads to FasterNet.
- **`Run-FasterNet.bat` no longer switches your hotspot on.** Share it from the app when you want to.
- **Games really stay on one connection.** In earlier test builds this only worked for login and chat, not for the
  matches themselves.
- **The dashboard and the tray show whether the proxy really works.** Earlier test builds always said
  "CONNECTED (21ms Mumbai Node)" when it was switched on.

### Security
- **Web sites can no longer control FasterNet.** In earlier test builds, any web
  site you visited could send commands to the dashboard and save a file in a folder of its choice. Now only the
  dashboard itself and programs on your computer can give commands, and browser extensions can only hand over
  downloads. Downloads started from the dashboard or an extension are only saved in your download folder or
  ComfyUI's model folder. If you have an earlier build, replace it.

### Known limits
- **WireGuard only works for blocked games,** not as a proxy for everything. FasterNet says so and doesn't start if you give
  `-vpn-conf` a WireGuard file.
- **`redundant` mode doesn't send anything twice.** For now it picks the link with the fewest connections.
- **The streaming bypass list only matches site names in SOCKS5 mode** (`faster-net socks`), not when FasterNet
  handles the whole computer.
- **Only downloads the server sends in parts can be resumed.** Others start again. A download that needs you to be
  signed in can't go on after FasterNet was closed, because it never saves your cookies; start it again from the browser.
