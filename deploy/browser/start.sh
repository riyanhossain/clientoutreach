#!/bin/sh
set -eu

if [ -z "${OUTREACH_VIEW_KEY:-}" ]; then
    echo "browser: OUTREACH_VIEW_KEY is required" >&2
    exit 1
fi

# Writable scratch areas live on tmpfs (/tmp) so the root filesystem can stay read-only.
export HOME="/tmp/home"
export XDG_CONFIG_HOME="/tmp/home/.config"
export XDG_CACHE_HOME="/tmp/home/.cache"
export XDG_RUNTIME_DIR="/tmp/runtime"
export DISPLAY=":99"

mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME" "$XDG_RUNTIME_DIR" /tmp/.X11-unix /data/profile
chmod 700 "$XDG_RUNTIME_DIR"
chmod 1777 /tmp/.X11-unix

# Remove stale Chromium profile lock symlinks left by an unclean stop.
rm -f /data/profile/SingletonLock /data/profile/SingletonSocket /data/profile/SingletonCookie

pids=""
cleanup() {
    for p in $pids; do
        kill "$p" 2>/dev/null || true
    done
    wait 2>/dev/null || true
}
trap 'cleanup; exit 0' TERM INT

# Virtual X11 display and VNC server, loopback-only inside the container.
# SecurityTypes None is safe here because Xtigervnc binds only to loopback
# and websockify enforces OUTREACH_VIEW_KEY on every HTTP and WebSocket request.
env -u OUTREACH_VIEW_KEY Xtigervnc "$DISPLAY" \
    -localhost yes \
    -rfbport 5900 \
    -SecurityTypes None \
    -geometry 1280x800 \
    -depth 24 \
    -AcceptSetDesktopSize=1 \
    -AlwaysShared \
    -nolisten tcp \
    &
vnc_pid=$!
pids="$pids $vnc_pid"

# Wait briefly for the X11 UNIX socket to appear.
i=0
while [ ! -S /tmp/.X11-unix/X99 ]; do
    if ! kill -0 "$vnc_pid" 2>/dev/null; then
        echo "browser: Xtigervnc exited early" >&2
        cleanup
        exit 1
    fi
    i=$((i + 1))
    if [ "$i" -ge 50 ]; then
        echo "browser: timed out waiting for X11 display" >&2
        cleanup
        exit 1
    fi
    sleep 0.1
done

# Ordinary Chromium (not headless mode) on the virtual display.
# Keeps Chromium's own Host and Origin checks (never --remote-allow-origins=*),
# and uses no fingerprint-spoofing or automation-hiding flags.
# --no-sandbox is required under Docker's default seccomp profile (which blocks
# CLONE_NEWUSER/unshare without CAP_SYS_ADMIN) and for Linux portability where
# AppArmor restricts unprivileged user namespaces; container hardening provides
# the boundary (read-only root, cap_drop ALL, no-new-privileges, non-root,
# isolated browser-N-net).
env -u OUTREACH_VIEW_KEY chromium \
    --no-sandbox \
    --user-data-dir=/data/profile \
    --remote-debugging-port=9222 \
    --no-first-run \
    --no-default-browser-check \
    --window-size=1280,800 \
    --window-position=0,0 \
    --disable-dev-shm-usage \
    --disable-gpu \
    about:blank \
    &
chrome_pid=$!
pids="$pids $chrome_pid"

# Ordinary Chromium binds --remote-debugging-port to loopback only (127.0.0.1:9222).
# Relay each non-loopback container address on port 9222 to 127.0.0.1:9222 without
# modifying Host or Origin headers so Chromium's own checks remain in force.
for ip in $(hostname -I); do
    case "$ip" in
        127.*|::1|fe80:*|FE80:*) continue ;;
        *:*)
            env -u OUTREACH_VIEW_KEY socat \
                "TCP6-LISTEN:9222,bind=[$ip],fork,reuseaddr" \
                "TCP4:127.0.0.1:9222" \
                &
            pids="$pids $!"
            ;;
        *)
            env -u OUTREACH_VIEW_KEY socat \
                "TCP4-LISTEN:9222,bind=$ip,fork,reuseaddr" \
                "TCP4:127.0.0.1:9222" \
                &
            pids="$pids $!"
            ;;
    esac
done

# Remote view: noVNC served by websockify on 6080, gated by OUTREACH_VIEW_KEY.
PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=/opt/outreach websockify \
    --web /usr/share/novnc \
    --web-auth \
    --file-only \
    --auth-plugin view_auth.HeaderAuth \
    0.0.0.0:6080 \
    127.0.0.1:5900 \
    &
ws_pid=$!
pids="$pids $ws_pid"

# Exit non-zero if any managed process stops unexpectedly.
while :; do
    for p in $pids; do
        if ! kill -0 "$p" 2>/dev/null; then
            echo "browser: process $p exited" >&2
            cleanup
            exit 1
        fi
    done
    sleep 1
done
