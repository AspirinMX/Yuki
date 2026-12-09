#!/usr/bin/env bash
set -euo pipefail

export DISPLAY="${DISPLAY:-:0}"
export LANG=zh_CN.UTF-8
export LANGUAGE=zh_CN:zh
export LC_ALL=zh_CN.UTF-8
export GTK_IM_MODULE=fcitx
export QT_IM_MODULE=fcitx
export XMODIFIERS=@im=fcitx

mkdir -p "$HOME/.vnc" /tmp/.X11-unix
# /tmp/.X11-unix is normally already 1777 and owned by root. Do not fail the
# start command if the image's ownership prevents chmod as the sandbox user.
chmod 1777 /tmp/.X11-unix 2>/dev/null || true

if ! xdpyinfo -display "$DISPLAY" >/dev/null 2>&1; then
    Xvfb "$DISPLAY" -ac -screen 0 1440x900x24 -nolisten tcp \
        >/tmp/xvfb.log 2>&1 &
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

# Start noVNC even before x11vnc exists. The proxy only connects upstream
# when a browser opens the WebSocket, so this is safe at template build time.
if ! pgrep -u "$(id -u)" -f '[n]ovnc_proxy|[w]ebsockify' >/dev/null 2>&1; then
    if command -v novnc_proxy >/dev/null 2>&1; then
        novnc_proxy --vnc 127.0.0.1:5900 --listen 6080 \
            --web /usr/share/novnc >/tmp/novnc.log 2>&1 &
    else
        websockify --web /usr/share/novnc 6080 127.0.0.1:5900 \
            >/tmp/novnc.log 2>&1 &
    fi
fi

for _ in $(seq 1 100); do
    (exec 3<>/dev/tcp/127.0.0.1/6080) 2>/dev/null && break
    sleep 0.2
done

# Keep the start command alive so E2B captures a running desktop.
exec sleep infinity
