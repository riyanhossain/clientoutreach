# Browser Environment Image (`deploy/browser`)

Container image for R6 browser environments (`browser-1` … `browser-5`, see [docs/architecture-fleet.md](../../docs/architecture-fleet.md) §16.2 and [docs/PRD-v2.md](../../docs/PRD-v2.md) §11.3, §15).

Runs ordinary Chromium (not headless mode) on a virtual X11 display inside the container, exposes the Chrome DevTools Protocol on port `9222`, and serves noVNC over websockify on port `6080`, both gated by `OUTREACH_VIEW_KEY`. No fingerprint-spoofing or automation-hiding flags are used.

---

## 1. Start contract (for CO-115, CO-116, and CO-128)

| Contract item | Value |
|---|---|
| Image build context | `deploy/browser/` |
| User | Non-root `65532:65532` (`outreach`) |
| Profile volume | Mount `browser-N-data` at `/data` (Chromium profile stored in `/data/profile`; directory mode `0700`, owned by `65532:65532`) |
| Required env | `OUTREACH_VIEW_KEY` — container exits with status `1` if unset or empty. Passed only to `websockify` and `automation_auth.py`; unset from Chromium and `Xtigervnc` environments. |
| Optional env | `TZ` — timezone inside the container (`tzdata` is installed) |
| Automation port | `9222` (container-internal only; never published). `fleet` connects to `browser-N:9222` with `Host: 127.0.0.1:9222` (or the container's IP) and omits `Origin` (or uses `Origin: http://127.0.0.1:9222`). |
| Automation port header | `X-Outreach-View-Key: <OUTREACH_VIEW_KEY>` — required, exactly once, on the first request of every connection to port `9222` (HTTP `/json/*` and the WebSocket upgrade alike). Missing, wrong or duplicated keys get `403 Forbidden` and the connection is closed before anything reaches Chromium. The header is removed before the request reaches Chromium (§3). |
| Remote view port | `6080` (container-internal only; never published). Serves noVNC static assets (`/vnc.html`, `/vnc_lite.html`, `/core/rfb.js`, etc.) and the VNC WebSocket at `/websockify`. |
| Remote view header | `X-Outreach-View-Key: <OUTREACH_VIEW_KEY>` — required on every HTTP (`GET`/`HEAD`) and WebSocket upgrade request to port `6080`. Missing or wrong key returns `403 Forbidden` with no `WWW-Authenticate` or `Set-Cookie` header. Directory listings are disabled (`--file-only`, returns `404`). |

### Compose hardening and resource settings for CO-115

```yaml
read_only: true
cap_drop: [ALL]
security_opt: ["no-new-privileges:true"]
tmpfs: ["/tmp:rw,nosuid,nodev,size=256m"]
mem_limit: 1g
restart: unless-stopped
```

- **No extra `security_opt`:** keep Docker's default seccomp profile (do not add `seccomp=unconfined` or a custom profile).
- **No `shm_size` required:** Chromium runs with `--disable-dev-shm-usage`, placing shared-memory scratch files under `/tmp` (tmpfs) instead of Docker's 64 MiB `/dev/shm`.
- **No `ports`:** neither `9222` nor `6080` is published on the host (invariant 13).
- **Networks:** attach `browser-N` only to `browser-N-net` (shared only with `fleet`).

---

## 2. Adopted open-source components (PRD-v2 §15)

All runtime components are installed unmodified from official Debian 13 (`trixie` / `trixie-security`) repositories on `debian:trixie-slim`. No paid tier, key, or third-party image is used.

All package pages, copyright files, and upstream licences below were verified on **2026-12-01**.

| Component | Debian Trixie package & version | Architectures | Licence | Paid features needed? | Sources (read 2026-12-01) |
|---|---|---|---|---|---|
| Base OS | `debian:trixie-slim` (Debian 13) | `amd64`, `arm64` | DFSG-free open-source licences | None | https://hub.docker.com/_/debian |
| Browser | `chromium` (`156.0.8078.114-1~deb13u1`) | `amd64`, `arm64` | BSD-3-Clause (core Chromium) + permissive/LGPL/MPL/Apache-2.0 third-party components | None | https://packages.debian.org/trixie/chromium · https://raw.githubusercontent.com/chromium/chromium/main/LICENSE |
| Virtual X11 display + VNC server | `tigervnc-standalone-server` (`1.15.0+dfsg-2.1~deb13u1`, provides `Xtigervnc`) | `amd64`, `arm64` | GPL-2.0-or-later | None | https://packages.debian.org/trixie/tigervnc-standalone-server · https://metadata.ftp-master.debian.org/changelogs//main/t/tigervnc/tigervnc_1.15.0+dfsg-2.1~deb13u1_copyright · https://raw.githubusercontent.com/TigerVNC/tigervnc/master/LICENCE.TXT |
| HTML5 VNC client | `novnc` (`1:1.6.0-2`) | `all` (`amd64` + `arm64`) | MPL-2.0 (core JS), BSD-2-Clause (HTML/CSS), SIL OFL-1.1 (fonts), CC-BY-SA-3.0 (images) | None | https://packages.debian.org/trixie/novnc · https://metadata.ftp-master.debian.org/changelogs//main/n/novnc/novnc_1.6.0-2_copyright · https://raw.githubusercontent.com/novnc/noVNC/master/LICENSE.txt |
| WebSocket-to-TCP proxy & static server | `websockify` (`0.12.0+dfsg1-4+b1`) | `amd64`, `arm64` | LGPL-3.0 | None | https://packages.debian.org/trixie/websockify · https://metadata.ftp-master.debian.org/changelogs//main/w/websockify/websockify_0.12.0+dfsg1-4_copyright · https://raw.githubusercontent.com/novnc/websockify/master/COPYING |
| Runtime for `view_auth.py` and the CDP relay `automation_auth.py` (standard library only) | `python3` (`3.13.5-1`), already installed as a dependency of `websockify` | `amd64`, `arm64` | PSF-2.0 | None | https://packages.debian.org/trixie/python3 · https://packages.debian.org/trixie/websockify |
| Web fonts | `fonts-liberation` (`1:2.1.5-3`) | `all` (`amd64` + `arm64`) | SIL OFL-1.1 | None | https://packages.debian.org/trixie/fonts-liberation · https://metadata.ftp-master.debian.org/changelogs//main/f/fonts-liberation/fonts-liberation_2.1.5-3_copyright |
| TLS roots & timezones | `ca-certificates` (`20250419+deb13u1`), `tzdata` (`2026f-0+deb13u1`) | `all` (`amd64` + `arm64`) | GPL-2.0 / MPL-2.0 (`ca-certificates`), Public Domain (`tzdata`) | None | https://packages.debian.org/trixie/ca-certificates · https://packages.debian.org/trixie/tzdata |

### Component choices

- **`Xtigervnc` (`tigervnc-standalone-server`) vs `xvfb` + `x11vnc`:** Both sets are packaged in Debian Trixie for `amd64` and `arm64` (`xvfb` `2:21.1.16-1.3+deb13u4`, MIT; `x11vnc` `0.9.17-1`, GPL-2.0-or-later; checked 2026-12-01 at https://packages.debian.org/trixie/xvfb and https://packages.debian.org/trixie/x11vnc). `Xtigervnc` combines the virtual X11 display and VNC server in one actively maintained process under the same GPL-2.0-or-later licence family, avoids `x11vnc` framebuffer polling overhead, and supports loopback-only binding (`-localhost yes`) and RandR resize (`-AcceptSetDesktopSize=1`).
- **Debian packages vs third-party browser images:** Maintained third-party images (`selenium/standalone-chromium`, `browserless/chromium`, `jlesage/chromium`, `linuxserver/chromium`) either pull in Selenium/Java overhead, use dual/commercial licensing, or bundle custom display/init stacks without `OUTREACH_VIEW_KEY` header gating. Building directly from `debian:trixie-slim` keeps the image small, transparent, free of third-party image trust, and portable across `amd64` and `arm64`.
- **Copyleft note (PRD-v2 §17):** `tigervnc-standalone-server` (GPL-2.0-or-later), `websockify` (LGPL-3.0), and `novnc` (MPL-2.0) run unmodified from Debian packages inside this separate container image. Review licence obligations before commercial distribution (not legal advice).

---

## 3. Chromium automation endpoint (CDP)

Facts checked against Chromium upstream source and Chrome for Developers documentation on **2026-12-01**:

- **Address binding (`--remote-debugging-port=9222`):** In ordinary Chromium (unlike `headless_shell`), `TCPServerSocketFactory::CreateLocalHostServerSocket` hardcodes listening on `127.0.0.1` (falling back to `::1`) and ignores `--remote-debugging-address` (source: `chrome/browser/devtools/remote_debugging_server.cc`, https://raw.githubusercontent.com/chromium/chromium/main/chrome/browser/devtools/remote_debugging_server.cc, read 2026-12-01). To reach port `9222` from `fleet` on `browser-N-net` while keeping Chromium itself on `127.0.0.1:9222`, `start.sh` runs `automation_auth.py` on port `9222` at each non-loopback container IP (see "Automation port authentication" below).
- **`--user-data-dir=/data/profile`:** Since Chrome 136, `--remote-debugging-port` is ignored when pointing at the default user data directory and requires a non-default `--user-data-dir` (source: Chrome for Developers, "Changes to remote debugging switches to improve security", https://developer.chrome.com/blog/remote-debugging-port, read 2026-12-01; `RemoteDebuggingServer::GetInstance` in `remote_debugging_server.cc`, read 2026-12-01). Storing the profile in `/data/profile` satisfies this requirement and persists signed-in sessions on the `browser-N-data` volume. `start.sh` clears stale `Singleton*` lock symlinks on startup so unclean container stops do not prevent restart.
- **`Host` header check:** `RequestIsSafeToServe` in `content/browser/devtools/devtools_http_handler.cc` (https://raw.githubusercontent.com/chromium/chromium/main/content/browser/devtools/devtools_http_handler.cc, read 2026-12-01) accepts only an IP address, `localhost` (`net::IsLocalHostname`), or an empty `Host` header, and rejects any other hostname (such as `Host: browser-1:9222`) with `500 Host header is specified and is not an IP address or localhost.`. Therefore `fleet` (CO-116) must set `Host: 127.0.0.1:9222` (or dial/send the container IP) on HTTP and WebSocket CDP requests.
- **`Origin` header check and `--remote-allow-origins`:** `DevToolsHttpHandler::OnWebSocketRequest` (same file, lines 845–870, read 2026-12-01) rejects any incoming WebSocket connection that carries an `Origin` header not same-origin with Chromium's bound address (`http://127.0.0.1:9222`) unless listed in `--remote-allow-origins`. Because this image **never** sets `--remote-allow-origins` (and never `--remote-allow-origins=*`), any web page loaded in Chromium sends its own `Origin` header and is rejected with `403 Forbidden` (`Rejected an incoming WebSocket connection from the <origin> origin`), while `fleet` (a non-browser Go client omitting `Origin`, or using `Origin: http://127.0.0.1:9222`) is accepted. Cross-origin `fetch()` calls to `/json/*` are also blocked because Chromium sends no `Access-Control-Allow-Origin` header.

### Automation port authentication (CO-143)

Some Docker runtimes don't isolate bridge networks from each other (OrbStack, `orbstack/orbstack#1944`), so a bot that can't resolve `browser-N` can still reach its IP. Port `9222` therefore needs the browser's key, as `6080` does.

- `automation_auth.py` (Python standard library only) listens on `9222` at each non-loopback container address. For every new connection it reads the first request head (up to 64 KiB, within 10 s) and requires exactly one `X-Outreach-View-Key` header equal to `OUTREACH_VIEW_KEY`, compared with `hmac.compare_digest`. Anything else gets `403 Forbidden` and the connection is closed; the relay connects to Chromium only after the check passes, so nothing reaches Chromium.
- On a match it removes that header, forwards the rest of the head unchanged and then splices bytes both ways. This covers the HTTP `/json/*` calls and the WebSocket upgrade to `/devtools/...` alike; later requests on the same connection pass as they are.
- `Host` and `Origin` pass unchanged, so Chromium's own checks above still apply.
- It never prints a header or the key. Its only output is one line naming the port it listens on.
- `deploy/browser/automation_auth_test.go` runs the script against a fake upstream (`TestAutomationPortRefusesWithoutKey`, `TestAutomationPortRelaysWithKey`).

---

## 4. Remote view authentication

Facts checked against `novnc/websockify` source on **2026-12-01**:

- `websockify` supports pluggable authentication via `--auth-plugin <module.Class>` on WebSocket upgrades (`handle_upgrade` -> `auth_connection`), and `--web-auth` extends the same check to HTTP `GET` and `HEAD` requests served from `--web` (other HTTP methods such as `POST` and `PUT` return `501 Unsupported method`). When the plugin raises `AuthenticationError`, `auth_connection` sends the error status and aborts the request (sources: https://raw.githubusercontent.com/novnc/websockify/master/websockify/websocketproxy.py, https://raw.githubusercontent.com/novnc/websockify/master/websockify/websockifyserver.py, and https://raw.githubusercontent.com/novnc/websockify/master/websockify/auth_plugins.py, read 2026-12-01).
- The built-in `BasicHTTPAuth` plugin uses `WWW-Authenticate: Basic` (which would prompt a browser if ever exposed), plain string equality, and passes credentials via `--auth-source` on the command line (visible in `/proc/<pid>/cmdline`).
- Instead, `deploy/browser/view_auth.py` implements `HeaderAuth(BasePlugin)` (~28 lines): it reads `OUTREACH_VIEW_KEY` from the environment of the `websockify` process only, requires exactly one `X-Outreach-View-Key` request header matching via `hmac.compare_digest` (rejecting missing, wrong, or duplicate headers), and raises `AuthenticationError(response_code=403, response_msg="Forbidden")` without `WWW-Authenticate` or `Set-Cookie`.
- `Xtigervnc` listens only on `127.0.0.1:5900` (`-localhost yes`, `-nolisten tcp`), so no external client can bypass `websockify`. A web page loaded inside Chromium cannot open `ws://127.0.0.1:6080/websockify` (browsers cannot attach custom headers to `new WebSocket()` and do not hold the key) nor read `http://127.0.0.1:6080/vnc.html` (`403 Forbidden`).

---

## 5. Container hardening and Chromium's sandbox

- **What stays on:** non-root user `65532:65532`, `--read-only` root filesystem with tmpfs on `/tmp`, `--cap-drop ALL`, `--security-opt no-new-privileges:true`, Docker's default seccomp profile, `--disable-dev-shm-usage`, and isolated `browser-N-net`.
- **Why Chromium runs with `--no-sandbox` (coordinator decision, 2026-12-01; recorded in [docs/architecture-fleet.md](../../docs/architecture-fleet.md) §16.2 / #370):**
  - Docker's default seccomp profile blocks `unshare` and `clone` with `CLONE_NEWUSER` unless `CAP_SYS_ADMIN` is present (source: https://raw.githubusercontent.com/moby/profiles/main/seccomp/default_linux.go lines 813–867, read 2026-12-01). Verified empirically on 2026-12-01: under Docker's default profile, `unshare -Ur` fails with `Operation not permitted` and Chromium exits with `No usable sandbox!`.
  - Chromium's setuid helper (`chromium-sandbox`) cannot run with `--cap-drop ALL` and `no-new-privileges:true`.
  - Shipping a custom seccomp profile allowing `CLONE_NEWUSER`/`unshare` would widen kernel attack surface and still fail on Ubuntu 24.04+ Linux hosts where AppArmor restricts unprivileged user namespaces (violating macOS/Linux portability, invariant 12).
  - **Trade-off recorded:** with `--no-sandbox`, a renderer exploit inside Chromium could read that single environment's session (the account it already holds), but remains confined by the container boundary: it cannot write the root filesystem, gain privileges, read `OUTREACH_VIEW_KEY` (unset from Chromium's environment), or reach any bot or the fleet.
  - Chromium's "unsupported command-line flag" info bar is intentionally left visible (no `--test-type` or extra hiding flags).

---

## 6. Memory measurements and proposed limit

Measured on **2026-12-01** on `linux/arm64` (Docker Engine 29.8.2 on OrbStack, cgroup v2) using a fresh hardened container (`--read-only --cap-drop ALL --security-opt no-new-privileges:true --tmpfs /tmp:rw,nosuid,nodev`) with signed-out pages only:

| Scenario | `docker stats` working set | cgroup `memory.current` (`anon` + `file`) | cgroup `memory.peak` | `/tmp` usage | `/data/profile` size |
|---|---|---|---|---|---|
| Idle (`about:blank`, settled 10 s) | 216.6 MiB | 285 MiB (176 MiB anon + 107 MiB file) | 451 MiB | 76 KiB | 3.4 MiB |
| Heavy public page (`https://en.wikipedia.org/wiki/World_War_II`, signed out, 16,919 DOM nodes, 66 images, scrolled) | 343.4 MiB | 504 MiB (287 MiB anon + 214 MiB file) | 510 MiB | 76 KiB | 6.4 MiB |
| Same heavy page with VNC client connected over websockify | 338.8 MiB | 505 MiB (288 MiB anon + 213 MiB file) | 510 MiB | 76 KiB | 6.4 MiB |
| Heavy JS public page (`https://github.com/torvalds/linux`, signed out, 2,287 DOM nodes) under `--memory 1g` | 299.3 MiB (29.2%) | 483 MiB (269 MiB anon + 211 MiB file) | 498 MiB (`oom: 0`) | 76 KiB | 6.7 MiB |

### Proposed Compose memory limit for CO-115

- **`mem_limit: 1g`** per `browser-N` container, with `tmpfs: ["/tmp:rw,nosuid,nodev,size=256m"]` (and no separate `shm_size`, because `--disable-dev-shm-usage` uses `/tmp`).
- Rationale: `1g` gives ~3x headroom over measured working set (~343 MiB) and ~2x over total cgroup peak (~510 MiB, of which ~214 MiB is reclaimable page cache), accommodates heavier JS web applications when a single tab is open at a time (R6-2), and prevents a runaway tab from exhausting an 8 GiB host when multiple environments exist.
