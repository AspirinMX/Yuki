#!/usr/bin/env bash
set -euo pipefail

export DISPLAY="${DISPLAY:-:0}"
export LANG=zh_CN.UTF-8
export LANGUAGE=zh_CN:zh
export LC_ALL=zh_CN.UTF-8

VNC_PASSWORD="${VNC_PASSWORD:-yukitest}"
# RFB VncAuth passwords are limited to 8 bytes.
VNC_PASSWORD="${VNC_PASSWORD:0:8}"
mkdir -p "$HOME/.vnc"

# TigerVNC Xvnc reads -PasswordFile on each new client handshake, so replacing
# the file atomically applies the per-sandbox password without restarting Xvnc.
printf '%s\n' "$VNC_PASSWORD" | vncpasswd -f > "$HOME/.vnc/passwd.tmp"
chmod 0600 "$HOME/.vnc/passwd.tmp"
mv -f "$HOME/.vnc/passwd.tmp" "$HOME/.vnc/passwd"

# Ensure yuki-desktopd is running after resume.
if ! pgrep -u "$(id -u)" -f '[y]uki-desktopd' >/dev/null 2>&1; then
    nohup env LISTEN_ADDR=":6080" VNC_ADDR="127.0.0.1:5900" DISPLAY="$DISPLAY" \
        /opt/yuki/yuki-desktopd </dev/null >/tmp/desktopd.log 2>&1 &
fi

for _ in $(seq 1 100); do
    (exec 3<>/dev/tcp/127.0.0.1/5900) 2>/dev/null && break
    sleep 0.2
done

for _ in $(seq 1 100); do
    curl -fsS --max-time 1 http://127.0.0.1:6080/healthz >/dev/null 2>&1 && break
    sleep 0.2
done

# Chrome refuses remote debugging on its default profile directory.
# Use a dedicated profile so CDP is available and the whole profile can be
# backed up and restored as one unit.
CHROME_PROFILE="$HOME/.config/google-chrome-yuki"
mkdir -p "$CHROME_PROFILE"

# Pick up the session bus created by XFCE so Chrome can talk to the desktop.
if [ -z "${DBUS_SESSION_BUS_ADDRESS:-}" ]; then
    XFCE_PID="$(pgrep -u "$(id -u)" -f '[x]fce4-session' | head -n 1 || true)"
    if [ -n "$XFCE_PID" ] && [ -r "/proc/$XFCE_PID/environ" ]; then
        DBUS_SESSION_BUS_ADDRESS="$(tr '\0' '\n' < "/proc/$XFCE_PID/environ" | sed -n 's/^DBUS_SESSION_BUS_ADDRESS=//p')"
        export DBUS_SESSION_BUS_ADDRESS
    fi
fi

if ! curl -fsS --max-time 1 http://127.0.0.1:9222/json/version >/dev/null 2>&1 \
    && ! pgrep -u "$(id -u)" -f '[r]emote-debugging-port=9222' >/dev/null 2>&1; then
    nohup google-chrome-stable \
        --password-store=basic \
        --user-data-dir="$CHROME_PROFILE" \
        --remote-debugging-port=9222 \
        --remote-debugging-address=127.0.0.1 \
        --no-first-run \
        --no-default-browser-check \
        --disable-dev-shm-usage \
        --disable-quic \
        --force-webrtc-ip-handling-policy=disable_non_proxied_udp \
        </dev/null >/tmp/chrome.log 2>&1 &
fi

for _ in $(seq 1 150); do
    curl -fsS --max-time 1 http://127.0.0.1:9222/json/version >/dev/null 2>&1 && break
    sleep 0.2
done

touch "$HOME/.vnc/ready"
