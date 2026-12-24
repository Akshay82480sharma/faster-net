<p align="center">
  <img src="docs/icon.png" width="128" alt="faster-net icon">
</p>

<h1 align="center">FasterNet</h1>

<p align="center">
  <strong>Use Wi-Fi, Ethernet and your phone's internet at the same time</strong><br>
  Made by <strong>Akshay Sharma</strong><br>
  Based on the open-source project <a href="https://github.com/net-merge/net-merge">net-merge</a>
</p>

**What FasterNet adds to net-merge:**

- **A dashboard** with live speeds, downloads and settings: `faster-net app`.
- **A parallel downloader** that fetches one file over all your connections at once: `faster-net download <url>`.
  You can pause a download and go on later, also after closing FasterNet.
  A browser extension (Chrome, Edge, Brave) and a clipboard watcher (Windows) can send downloads to it.
- **A speed test** that shows how much each connection contributed.
- **Games stay on one connection.** Traffic on the ports used by Valorant, CS2 and some other games goes over a USB
  phone if one is plugged in. Your ping is still that connection's own ping: FasterNet can't lower it.
- **Priorities and modes** to decide when each connection is used, for example to save mobile data.
- **Several USB phones at once**, and sharing the combined connection through Windows Mobile Hotspot.
- **Optional proxy support:** SOCKS5, HTTPS or the Cloudflare WARP app. FasterNet isn't a VPN and doesn't encrypt
  your traffic itself. WireGuard only works for blocked games, see below.
- **Blocked games get through:** if your network cuts Riot's games or Steam, their sign-in can go through a WireGuard
  tunnel while everything else keeps its speed. Set it up in *Settings > Games*. Check that your network's rules allow it.

<p align="center">
  <a href="https://github.com/Akshay82480sharma/faster-net/releases/latest">Download</a> ·
  <a href="#install">Install</a> ·
  <a href="#add-a-second-connection">Add a second connection</a> ·
  <a href="#troubleshooting">Troubleshooting</a> ·
  <a href="docs/DEVELOPING.md">How it works</a>
</p>

<p align="center">
  <a href="https://github.com/Akshay82480sharma/faster-net/actions/workflows/ci.yml"><img src="https://github.com/Akshay82480sharma/faster-net/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/Akshay82480sharma/faster-net/releases"><img src="https://img.shields.io/github/v/release/Akshay82480sharma/faster-net" alt="Latest release"></a>
  <a href="https://github.com/Akshay82480sharma/faster-net/releases"><img src="https://img.shields.io/github/downloads/Akshay82480sharma/faster-net/total" alt="Downloads"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/Akshay82480sharma/faster-net" alt="MIT license"></a>
  <img src="https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux-blue" alt="Windows, macOS and Linux">
</p>

<p align="center">
  <img src="docs/app.png" width="760" alt="The FasterNet window: Wi-Fi, a USB phone and Ethernet drawn as three coloured lines that join into one, with the total speed and a graph of the last minute">
  <br>
  <sub>The app window, with sample speeds.</sub>
</p>

<p align="center">
  <img src="docs/demo.gif" width="600" alt="Speed test on a Mac with Wi-Fi and an Android phone: the faster-net menu shows both connections carrying traffic, and the download reaches about 326 Mbit/s">
  <br>
  <sub>Recorded with net-merge, on a Mac with Wi-Fi + an Android phone. The menu shows both connections working at once. <a href="docs/demo.mp4">Watch the full 45-second video.</a></sub>
</p>

faster-net uses all your network adapters together. It works on **Windows, macOS and Linux**. It is free.
You don't need an account, a server or a VPN.

In net-merge's own test, with Wi-Fi + an Android USB tether + an iPhone hotspot and 9 downloads at once, the total
was **232-303 Mbit/s**. The fastest connection alone gave about 121 Mbit/s. FasterNet hasn't been measured separately
yet, and your result depends on your connections.

## How it helps

faster-net gives every new connection to one of your links. When an app opens many connections, they
spread over all your links.

- **Good for:** Steam and game downloads, browsers, system updates, cloud uploads (Google Drive),
  download managers like IDM, torrents.
- **Not for:** one single connection. One connection always uses one link, so one big file from one
  connection does not get faster. `faster-net download` splits a file into several connections, and browsers
  can too; see the tip under [Use it](#use-it).
- **Works for every app**, TCP and UDP, IPv4 and IPv6. You do not set up a proxy.
- **Smart:** new connections are shared out evenly, or by speed with `faster-net mode speed`. A link with no
  internet gets none until it works again.
- **Safe:** if faster-net crashes, your internet keeps working.
- **Light:** about 0.18 CPU cores per 100 Mbit/s, measured with net-merge.

## Install

**macOS and Linux**: paste this into a terminal.

```
curl -fsSL https://raw.githubusercontent.com/Akshay82480sharma/faster-net/main/install.sh | sh
```

**Windows**: paste this into PowerShell.

```
irm https://raw.githubusercontent.com/Akshay82480sharma/faster-net/main/install.ps1 | iex
```

Antivirus blocked it? Download [faster-net-setup.exe](https://github.com/Akshay82480sharma/faster-net/releases/latest/download/faster-net-setup.exe)
and double-click it instead.

That's it: faster-net is installed and its icon appears in the menu bar or tray. To start it at sign-in, tick
*Start at sign-in* in its menu. To update, run the same command again.

<details>
<summary><strong>Rather type the commands yourself?</strong> One block per system, each ready to paste.</summary>
<br>

**macOS**:

```
curl -fsSL https://github.com/Akshay82480sharma/faster-net/releases/latest/download/faster-net-macos-universal.tar.gz | tar -xz -C /tmp faster-net && sudo /tmp/faster-net install && faster-net tray
```

**Linux** (any CPU):

```
curl -fsSL https://github.com/Akshay82480sharma/faster-net/releases/latest/download/faster-net-linux-$(uname -m).tar.gz | tar -xz -C /tmp faster-net && sudo install -m 755 /tmp/faster-net /usr/local/bin/ && sudo setcap cap_net_admin,cap_net_raw+ep /usr/local/bin/faster-net
```

**Windows by hand**: download [faster-net-setup.exe](https://github.com/Akshay82480sharma/faster-net/releases/latest/download/faster-net-setup.exe)
and run it. Windows may warn because the app is not signed yet: click *More info*, then *Run anyway*.
There is also a [portable zip](https://github.com/Akshay82480sharma/faster-net/releases/latest/download/faster-net-portable.zip).

Then start it with `faster-net tray` (Linux, macOS) or from the Start menu (Windows).
</details>

<details>
<summary><strong>Good to know</strong></summary>
<br>

- **Which CPUs:** x86-64, ARM64 and Apple Silicon, ARMv7, ARMv6 (Raspberry Pi), x86 32-bit, RISC-V,
  PowerPC (ppc64le), s390x and LoongArch.
- **No password prompts:** on Linux the install gives faster-net the network rights it needs (`setcap`), and on
  macOS `faster-net install` adds one rule so that only `faster-net tray` can run as root without a password.
- **Linux tray icon:** needs a desktop with StatusNotifierItem support: KDE, XFCE, Cinnamon, LXQt, Budgie,
  or GNOME with the *AppIndicator and KStatusNotifierItem Support* extension (Ubuntu already has it).
- **Firewall:** if it blocks unknown traffic, trust the `faster-net` interface
  (for example `firewall-cmd --zone=trusted --add-interface=faster-net`).
</details>

## Uninstall

**macOS and Linux**: paste this into a terminal. It stops faster-net and removes it.

```
curl -fsSL https://raw.githubusercontent.com/Akshay82480sharma/faster-net/main/install.sh | sh -s -- uninstall
```

**Windows**: paste this into PowerShell, or use *Settings > Apps > Installed apps > FasterNet > Uninstall*.

```
& "$env:ProgramFiles\FasterNet\faster-net.exe" quit; Start-Process "$env:ProgramFiles\FasterNet\unins000.exe" '/SILENT' -Verb RunAs -Wait
```

Your network goes back to normal as soon as faster-net stops: it removes its virtual adapter and routes
when it quits, and even after a crash.

<details>
<summary><strong>Rather type the commands yourself?</strong> One block per system.</summary>
<br>

Each block first stops the tray and turns off start at sign-in, then removes faster-net.

**macOS**:

```
faster-net quit; faster-net autostart off; sudo faster-net uninstall
```

**Linux**:

```
faster-net quit; faster-net autostart off; sudo rm -f /usr/local/bin/faster-net
```

**Windows portable zip**: run `faster-net.exe autostart off` in its folder, quit the tray, then delete the folder.

**NixOS**: remove `programs.faster-net` (and the `faster-net` input) from your configuration and rebuild.
</details>

### NixOS

```nix
# flake.nix
inputs.faster-net.url = "github:Akshay82480sharma/faster-net";

# configuration.nix (with `inputs` passed via specialArgs)
imports = [ inputs.faster-net.nixosModules.default ];
programs.faster-net = {
  enable = true;
  autostart = true;   # optional: start the tray in every graphical session
};
```

To try it without installing: `sudo nix run github:Akshay82480sharma/faster-net -- run`.

## Add a second connection

faster-net needs **two or more** real connections. Use Wi-Fi plus one of these: a phone (USB tethering or
hotspot), an Ethernet cable, or a second Wi-Fi. Plug it in and faster-net adds it within a few seconds.
When you unplug it, its connections move to the others.

**Windows and Linux:** plug the phone in and turn on *USB tethering* (Android) or *Personal Hotspot*
(iPhone). That is all.

**Mac with an iPhone** (nothing extra to install)
1. Plug the iPhone in with a cable. Tap *Trust* on the iPhone if it asks.
2. On the iPhone, open *Settings > Personal Hotspot* and turn on *Allow Others to Join*.
3. An **iPhone USB** network appears on the Mac. faster-net adds it in a few seconds.

**Mac with an Android phone** (needs the app **TetherKit**)

macOS cannot use Android USB tethering by itself. The app **TetherKit** adds that support.
1. Install and open TetherKit.
2. Plug the phone in and turn on *USB tethering* in the phone's settings.
3. Click **Apply** in TetherKit. faster-net adds the new network in a few seconds.

> **Start faster-net first, then connect the Android phone.** macOS drops the TetherKit connection each
> time faster-net starts or quits. Pausing and resuming is safe: faster-net keeps its virtual adapter while
> paused. If the phone link disappears, click **Apply** in TetherKit again. The iPhone is not affected.

A phone uses its mobile data, so part of your traffic goes through it while faster-net runs. Quit
faster-net when you do not want that. With an iPhone, small things (a mail check, a chat message) stay
on your other connection when it is at least as fast; see [Use it](#use-it).

## Use it

1. Start faster-net. A tray icon appears (menu bar on Mac).
2. The icon is **in colour** when it is merging and **grey** when it is paused.
3. **It pauses by itself** when fewer than two connections have internet, because there is nothing to
   merge, and the menu says *Paused: One Connection*. It **starts again by itself** when a second
   connection works. If you pause or start it yourself, that choice wins: it will not start again after
   you paused it. Untick *Auto-Pause* in the menu to switch this off, or run
   `faster-net tray -auto-pause=false`.
4. **Hover** the icon to see the speed of each connection and the total.
5. **Right-click** the icon (on Mac, click it) to open the menu. It shows each connection's speed (in
   Mbps), and the buttons *Pause Merging* / *Start Merging* and *Quit*. The
   line above *Quit* is the version you are running, like `v0.3.3`. With *Check For Updates*
   ticked (the default), faster-net reads the newest release number from GitHub (at start, and again every
   6 hours) and the line says *v0.3.3 (Update Available)* if there is one; click it to open
   the releases page. Click a connection to cap it at 1, 2, 5, 10, 20, 50 or 100 Mbit/s
   (or *Unlimited*). For any other speed, from a terminal: `faster-net limit "Ethernet 2" 25` (Mbit/s; 0 or
   `unlimited` removes the cap), and `faster-net limit` lists what is set. The cap covers its downloads and
   uploads and is remembered after a restart. Only traffic faster-net relays is capped: an app bound directly
   to an adapter (for example qBittorrent on a fixed interface) ignores it.
6. **Phone hotspots.** A phone that shares its mobile data gets warm when its radio never rests.
   faster-net recognises an iPhone hotspot (USB or Wi-Fi) and always does these, which cost no speed:
   - It checks the phone for internet every 2 minutes instead of every 15 seconds, and not at all while
     data is arriving over it. Idle connections on it are kept alive every 2 minutes, not every 30 seconds.
   - Single connections (a mail check, a chat message) go to your other connection when that one is at
     least as fast as the phone and not busy. A phone that is faster than your other connection, for
     example 5G next to slow broadband, still gets them. Once several connections are busy, the phone
     joins in as usual.

   **Cool Down Phone** in the menu is off unless you tick it. Ticked, a download gets the
   phone's full speed for the first 3 minutes; after that the phone is held at 20 Mbit/s and the menu
   shows *cooling 20*, until it has had a 3-minute rest. This costs speed, so it is your choice;
   it is remembered after a restart. `faster-net tray -phone-cool 10` changes the 20, and
   `-phone "Ethernet 5"` treats another adapter, for example an Android phone, as a phone hotspot.
7. **Games and calls.** Tick *Game Mode* (off by default). While one
   connection carries a game or a voice call (a steady stream of small UDP packets for a few seconds), new
   connections go over your other ones. Nothing is slowed down and open downloads stay where they are. It
   is remembered after a restart. Matches of Valorant, CS2 and some other games also stay on a USB phone if one
   is plugged in, with or without *Game Mode*; `-game-nic` picks another adapter.
8. To start it at sign-in: tick *Start at Sign-In* in the menu (or the box in the Windows installer, or run
   `faster-net autostart on`). On a Mac this needs `sudo faster-net install` once.

Tips:
- Torrent clients already use every connection. Leave qBittorrent's network interface on *Any interface*.
- **Faster browser downloads.** A browser downloads a file over one connection, so it uses one link. Chrome,
  Edge, Brave and other Chromium browsers can split it over several connections instead:
  1. Open `chrome://flags/#enable-parallel-downloading` (Edge: `edge://flags/#enable-parallel-downloading`,
     Brave: `brave://flags/#enable-parallel-downloading`).
  2. Set *Parallel downloading* to *Enabled* and click *Relaunch*.

  Firefox has no such setting; for big files use a download manager, for example `aria2c -x 8 -s 8 <link>`.
  Splitting only helps when the server allows downloading parts of a file, which most large download
  sites do.
- Leave *Use All Adapters* ticked. Untick it only if you must reach a
  site that only has IPv6.
- `faster-net list` shows which connections are used and why others are skipped. `faster-net status`
  shows live numbers.

## Troubleshooting

<details>
<summary><strong>A second connection does not make things faster</strong></summary>
<br>

You only gain speed when each connection reaches the internet by its own path. Wi-Fi from your home
router plus a phone on mobile data works. Wi-Fi and Ethernet plugged into the **same router** do not: they
share one internet line, so the total stays the same.

Also remember that one connection always uses one link. Many parallel connections (Steam, browsers,
download managers) are what speed up. Run `faster-net status` to see how many connections each link carries.
</details>

<details>
<summary><strong>A connection shows "no internet" but websites work on it</strong></summary>
<br>

faster-net checks each connection by connecting to `1.1.1.1` and `8.8.8.8`. Some networks block those
(mainland China, some colleges and offices), so a working connection looks dead and gets no traffic.
Pick another check in the tray under *Internet Check*:

- *Microsoft + Apple*: for networks that block only public DNS addresses.
- *AliDNS (China)*: `223.5.5.5` and `223.6.6.6`.
- *Network's Own DNS*: asks the DNS server each connection got from its router, ISP or phone.
- *Custom DNS*: DNS servers you choose. Set them in a terminal, which also picks this check:
  `faster-net internet-check 223.5.5.5 119.29.29.29`

The same works without the menu: `faster-net internet-check network` (run `faster-net internet-check`
alone to see the choices). The DNS checks ask for a random name under `check.buildwithsoul.tech`, so no cache
can answer for a dead connection.
</details>

<details>
<summary><strong>It does nothing while a VPN is on</strong></summary>
<br>

A VPN app on your computer (ProtonVPN, NordVPN and others) sends all your internet through itself.
faster-net then has nothing to share, so nothing gets faster. Using the VPN on only one link is not
safe either: anything sent over the other link skips the VPN.

Fix: set up the VPN on your routers instead, and turn the VPN app off on the computer. Most VPN
providers have a guide for routers. faster-net then works as normal, and all your traffic still goes
through the VPN.
</details>

<details>
<summary><strong>A connection does not show up</strong></summary>
<br>

Run `faster-net list`. It shows which connections are used and why the others are skipped, for example
"no default gateway" (the link has no internet yet).

- **iPhone on a Mac:** plug it in, tap *Trust*, and turn on *Settings > Personal Hotspot > Allow Others to
  Join*. If the **iPhone USB** network in *System Settings > Network* stays inactive, turn off its
  **Disable unless needed** switch.
- **Android on a Mac:** install **TetherKit** and click **Apply** (see above).
- **Phone on Windows:** if the phone does not appear in *Network Settings*, install your phone maker's USB
  driver.
</details>

<details>
<summary><strong>The Android connection disappears on a Mac</strong></summary>
<br>

macOS drops the TetherKit connection each time faster-net starts or quits (pausing and resuming is safe).
Start faster-net first, then connect the phone. If it vanishes, click **Apply** in TetherKit again.
</details>

<details>
<summary><strong>My iPhone gets hot</strong></summary>
<br>

A phone sharing its mobile data at full speed for a long time gets warm, more so while it also charges
over the cable. faster-net cannot read the phone's temperature, so it limits the work instead: tick
*Cool Down Phone* in the menu (see [Use it](#use-it)). That costs some speed on long downloads.

Still too warm? Give the phone less to do:

- Start faster-net with a lower cool-down speed, for example `faster-net tray -phone-cool 5`.
- Or click the phone's line in the menu and pick a fixed cap, for example 10 Mbit/s.

`faster-net list` shows *(phone hotspot)* next to an adapter it treats this way. An Android phone is not
recognised by itself: name its adapter with `-phone`, for example `faster-net tray -phone "Ethernet 5"`.
</details>

<details>
<summary><strong>Windows uses only one network</strong></summary>
<br>

Windows can switch Wi-Fi off when Ethernet is plugged in. Open the Group Policy Editor (`gpedit.msc`),
go to *Computer Configuration > Administrative Templates > Network > Windows Connection Manager*, and set
**Minimize the number of simultaneous connections to the Internet or a Windows domain** to **Disabled**.
</details>

<details>
<summary><strong>Windows: "open TUN" error, Windows could not create the virtual adapter</strong></summary>
<br>

The log shows `Failed to setup adapter` or `Timed out waiting for device query`. Windows itself failed to
set up the adapter faster-net creates; `wintun.dll` is fine (faster-net checks it before this step).

1. Install pending Windows updates and restart. This fixed it for one user.
2. Open Device Manager, choose *View > Show hidden devices*, open *Network adapters*, and uninstall every
   `faster-net` or `Wintun` entry. Restart and start faster-net again.
3. If a PC optimizer or debloat tool turned off services or drivers, undo its changes. faster-net itself
   turns the one it needs, the Network Setup Service, back on.
</details>

<details>
<summary><strong>macOS says it cannot open faster-net, or Windows says "protected your PC"</strong></summary>
<br>

The apps are not code-signed yet. On macOS run `xattr -d com.apple.quarantine faster-net`. On Windows click
*More info*, then *Run anyway*.
</details>

<details>
<summary><strong>The menu says "Paused: One Connection"</strong></summary>
<br>

faster-net only has something to do with two or more connections that have internet, so it waits. Plug
in or connect the second one (see *Add a second connection*) and it starts by itself after a few seconds.
To merge anyway, choose *Start Merging* (it then stays on until a second connection has come and gone), or
untick *Auto-Pause*.

Switching merging on or off cuts the connections that are open at that moment, which is why it waits 10
seconds with nothing moving before pausing (2 minutes if a download or upload is still going) and
3 seconds before resuming,
and never switches by itself more than once every 30 seconds.
</details>

<details>
<summary><strong>I cannot find the tray icon</strong></summary>
<br>

On Windows it may be behind the `^` arrow next to the clock. On macOS it is in the menu bar. On Linux the
desktop needs StatusNotifierItem support (KDE, XFCE, Cinnamon, LXQt, Budgie, or GNOME with the *AppIndicator
and KStatusNotifierItem Support* extension).

**Waybar (Sway, Hyprland).** Show the speed in the bar with a custom module, no tray needed:

```jsonc
"custom/faster-net": {
    "exec": "faster-net status -waybar",
    "return-type": "json",
    "interval": 2,
    "on-click": "faster-net on",
    "on-click-right": "faster-net off"
}
```

Add `"custom/faster-net"` to `modules-right`. The two clicks switch a running `faster-net tray` or `run`.
</details>

<details>
<summary><strong>A site asks me to log in again</strong></summary>
<br>

faster-net may use a different IP for each connection, and some sites tie your login to one IP. That is a
limit of splitting connections over several links.
</details>

## Commands

```
faster-net tray            tray icon (the normal way to run it)
faster-net on | off        start / pause merging in the running tray
faster-net quit            pause and close the tray
faster-net status | list   live numbers / which connections are used
faster-net download <url>  download over all connections; run it again to go on after a stop
faster-net game-tunnel <file.conf>|on|off|status   get games through a network that blocks them
faster-net alias "Ethernet 5" "Home"   show an adapter under your own name
faster-net internet-check  how each connection is checked for internet (see Troubleshooting)
faster-net autostart on|off|status
faster-net socks           plain SOCKS5 proxy on 127.0.0.1:1080 (no admin, per app)
faster-net cleanup         remove leftover routes after a crash
faster-net install         macOS only: `sudo faster-net install` (see above)
```

More flags and details are in [docs/DEVELOPING.md](docs/DEVELOPING.md).

## Good to know

- Needs admin (Windows), `CAP_NET_ADMIN` (Linux) or `sudo faster-net install` once (macOS).
- Some sites tie your login to one IP. faster-net may use a different IP for each connection, so such a
  site can ask you to log in again.
- If your connections differ in IPv6 support, sites that only have IPv6 are not reachable while the box
  above is ticked.

## Privacy

FasterNet has no accounts, analytics or telemetry. Besides passing on your apps' traffic and what you download
with it, it connects to:

- `1.1.1.1` and `8.8.8.8` (Cloudflare and Google), to see whether each connection has internet. No data is sent.
  With another *Internet Check* it is Microsoft and Apple, AliDNS, or DNS servers, which are asked for a random name
  under `check.buildwithsoul.tech`.
- The server in your WireGuard file, only if you set one up for blocked games and use such a game.
- `api.github.com`, to read the newest version number at start and every 6 hours, unless you untick
  *Check For Updates*.

## More

- What changed in each version: [CHANGELOG.md](CHANGELOG.md)
- How it works, building from source, tests: [docs/DEVELOPING.md](docs/DEVELOPING.md)
- Want to help? [CONTRIBUTING.md](CONTRIBUTING.md). Found a security problem? [SECURITY.md](SECURITY.md)
- License: MIT, see `LICENSE`. Third-party parts: `THIRD-PARTY-NOTICES.md`.
