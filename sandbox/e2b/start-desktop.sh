#!/usr/bin/env bash
set -euo pipefail

export DISPLAY="${DISPLAY:-:0}"
export LANG=zh_CN.UTF-8
export LANGUAGE=zh_CN:zh
export LC_ALL=zh_CN.UTF-8

mkdir -p "$HOME/.vnc" /tmp/.X11-unix
# /tmp/.X11-unix is normally already 1777 and owned by root. Do not fail the
# start command if the image's ownership prevents chmod as the sandbox user.
chmod 1777 /tmp/.X11-unix 2>/dev/null || true

# Seed an initial VNC password file so Xvnc starts cleanly with VncAuth enabled.
# init-desktop.sh atomically replaces this file with the per-sandbox password.
if [ ! -f "$HOME/.vnc/passwd" ]; then
    printf '%s\n' "yukiinit" | vncpasswd -f > "$HOME/.vnc/passwd"
    chmod 0600 "$HOME/.vnc/passwd"
fi

if ! xdpyinfo -display "$DISPLAY" >/dev/null 2>&1; then
    Xvnc "$DISPLAY" \
        -geometry 1440x900 \
        -depth 24 \
        -localhost \
        -rfbport 5900 \
        -SecurityTypes VncAuth \
        -PasswordFile "$HOME/.vnc/passwd" \
        -AlwaysShared \
        -AcceptSetDesktopSize=1 \
        -FrameRate=30 \
        -nolisten tcp \
        >/tmp/xvnc.log 2>&1 &
    for _ in $(seq 1 100); do
        xdpyinfo -display "$DISPLAY" >/dev/null 2>&1 && break
        sleep 0.2
    done
fi

if ! pgrep -u "$(id -u)" -f '[x]fce4-session' >/dev/null 2>&1; then
    dbus-run-session -- startxfce4 >/tmp/xfce.log 2>&1 &
    for _ in $(seq 1 100); do
        pgrep -u "$(id -u)" -f '[x]fce4-session' >/dev/null 2>&1 && break
        sleep 0.2
    done
fi

if ! pgrep -u "$(id -u)" -f '[y]uki-desktopd' >/dev/null 2>&1; then
    LISTEN_ADDR=":6080" VNC_ADDR="127.0.0.1:5900" DISPLAY="$DISPLAY" \
        /opt/yuki/yuki-desktopd >/tmp/desktopd.log 2>&1 &
fi

for _ in $(seq 1 100); do
    curl -fsS --max-time 1 http://127.0.0.1:6080/healthz >/dev/null 2>&1 && break
    sleep 0.2
done

# Keep the start command alive so E2B captures a running desktop.
exec sleep infinity
