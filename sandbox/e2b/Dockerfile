# syntax=docker/dockerfile:1.7

FROM ubuntu:24.04

ARG DEBIAN_FRONTEND=noninteractive
ENV LANG=zh_CN.UTF-8 \
    LANGUAGE=zh_CN:zh \
    LC_ALL=zh_CN.UTF-8

# Desktop, TigerVNC (Xvnc), X11 input/clipboard tools, and the lean set of apps
# Yuki needs inside the 10 GB E2B sandbox. Legacy Xvfb/x11vnc/noVNC/websockify
# and fcitx5 are replaced by TigerVNC + yuki-desktopd.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        wget \
        gnupg \
        xz-utils \
        locales \
        dbus-x11 \
        procps \
        tigervnc-standalone-server \
        tigervnc-tools \
        x11-utils \
        x11-xserver-utils \
        xauth \
        xclip \
        xdotool \
        scrot \
        xfce4 \
        xfce4-terminal \
        thunar \
        mousepad \
        evince \
        ristretto \
        file-roller \
        galculator \
        xfce4-screenshooter \
        libreoffice-writer \
        libreoffice-calc \
        libreoffice-impress \
        fonts-noto-cjk \
        fonts-noto-color-emoji \
        fonts-liberation \
        fonts-dejavu-core \
        python3 \
        python3-websocket \
        git \
        xdg-utils \
        desktop-file-utils \
        shared-mime-info \
        libgl1 \
        libegl1 \
        libgles2 \
    && locale-gen zh_CN.UTF-8 \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# Google Chrome stable, installed from Google's .deb. Ubuntu's chromium is a
# snap transitional package and must not be used inside the template.
RUN curl -fsSL -o /tmp/google-chrome.deb \
        https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb \
    && apt-get update \
    && apt-get install -y /tmp/google-chrome.deb \
    && rm -f /tmp/google-chrome.deb \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

COPY yuki-desktopd start-desktop.sh init-desktop.sh cdp.py /opt/yuki/
RUN chmod 0755 /opt/yuki/yuki-desktopd /opt/yuki/start-desktop.sh /opt/yuki/init-desktop.sh /opt/yuki/cdp.py \
    && mkdir -p /home/user/.config /home/user/.vnc \
    && chown -R user:user /home/user/.config /home/user/.vnc

# E2B starts this command when the template is snapshotted. It launches Xvnc,
# XFCE, and yuki-desktopd (:6080); Chrome and per-sandbox VNC password are
# configured by init-desktop.sh on sandbox start/resume.
CMD ["/opt/yuki/start-desktop.sh"]
