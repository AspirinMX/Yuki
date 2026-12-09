#!/usr/bin/env bash
set -euo pipefail

export DISPLAY="${DISPLAY:-:0}"
export LANG=zh_CN.UTF-8
export LANGUAGE=zh_CN:zh
export LC_ALL=zh_CN.UTF-8
export GTK_IM_MODULE=fcitx
export QT_IM_MODULE=fcitx
export XMODIFIERS=@im=fcitx

VNC_PASSWORD="${VNC_PASSWORD:-yukitest}"
# RFB passwords are limited to 8 bytes.
VNC_PASSWORD="${VNC_PASSWORD:0:8}"
mkdir -p "$HOME/.vnc"

x11vnc -storepasswd "$VNC_PASSWORD" "$HOME/.vnc/passwd" >/dev/null 2>&1
chmod 0600 "$HOME/.vnc/passwd"

if ! pgrep -u "$(id -u)" -f '[x]11vnc' >/dev/null 2>&1; then
    x11vnc -display "$DISPLAY" -localhost -rfbauth "$HOME/.vnc/passwd" \
        -forever -shared -noxdamage -repeat -bg \
        -o "$HOME/.vnc/x11vnc.log"
fi

for _ in $(seq 1 100); do
    (exec 3<>/dev/tcp/127.0.0.1/5900) 2>/dev/null && break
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

if ! pgrep -u "$(id -u)" -f '[g]oogle-chrome' >/dev/null 2>&1; then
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
        >/tmp/chrome.log 2>&1 &
fi

for _ in $(seq 1 150); do
    curl -fsS --max-time 1 http://127.0.0.1:9222/json/version >/dev/null 2>&1 && break
    sleep 0.2
done

touch "$HOME/.vnc/ready"
