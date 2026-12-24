# Third-party notices

FasterNet is licensed under the Apache License 2.0 (see `LICENSE`). It links the following libraries, all under permissive
licenses (license texts are in each project's repository and in the Go module cache):

| Component | License | Use |
|---|---|---|
| [tun2socks](https://github.com/xjasonlyu/tun2socks) | MIT | TUN device + userland TCP/IP stack glue |
| [gVisor](https://github.com/google/gvisor) (netstack) | Apache-2.0 | userland TCP/IP stack |
| [wireguard-go](https://git.zx2c4.com/wireguard-go) / [wintun Go bindings](https://git.zx2c4.com/wintun-go) | MIT | Windows TUN device access, tunnel for blocked games |
| [fyne.io/systray](https://github.com/fyne-io/systray) | Apache-2.0 | system tray icon |
| [vishvananda/netlink](https://github.com/vishvananda/netlink) | Apache-2.0 | Linux TUN addresses and routes, default-route discovery |
| golang.org/x/sys, golang.org/x/net, golang.org/x/time, golang.org/x/crypto | BSD-3-Clause | Windows and Linux system APIs, support code |
| Other transitive modules (see `go.mod` / `go.sum`) | MIT / Apache-2.0 / BSD | |

## Earlier open-source work

FasterNet contains code from earlier MIT-licensed work. That code stays under the MIT licence, and its copyright
notice is in `THIRD-PARTY-LICENSES.txt`.

## Prism Download Manager

The downloader's checks when resuming (is it still the same file, and does each part come from it) follow ideas
from [Prism](https://github.com/FortoGraphy/prism-download-manager), MIT, Copyright (c) 2026 Jan Sechovec and
Prism contributors. No code was copied.

## Plexo

The browser bridge (`internal/downloader/bridge.go`) follows the hand-over steps, messages and ports of
[Plexo](https://github.com/anmolkapil/plexo), MIT, Copyright (c) 2026 Anmol Kapil.

## Wintun

The installer and portable zip include `wintun.dll`, the prebuilt, signed driver from
<https://www.wintun.net/>, unmodified, under the Prebuilt Binaries License. Copyright (C) 2018-2021
WireGuard LLC. The license text is shipped next to it as `wintun-LICENSE.txt`. The DLL is not stored
in this repository: `scripts/fetch-wintun.ps1` downloads it and verifies its SHA-256 and its
WireGuard LLC code signature.
