# syntax=docker/dockerfile:1.7

FROM ubuntu:24.04

ARG DEBIAN_FRONTEND=noninteractive
ENV LANG=zh_CN.UTF-8 \
    LANGUAGE=zh_CN:zh \
    LC_ALL=zh_CN.UTF-8 \
    GTK_IM_MODULE=fcitx \
    QT_IM_MODULE=fcitx \
    XMODIFIERS=@im=fcitx

# Desktop, input method, remote access and the small set of tools Yuki needs.
# Keep this list lean: the sandbox has a 10 GB total disk.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        wget \
        gnupg \
        xz-utils \
        locales \
        dbus-x11 \
        xvfb \
        x11-utils \
        x11-xserver-utils \
        xauth \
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
        fcitx5 \
        fcitx5-chinese-addons \
        fcitx5-frontend-gtk3 \
        fcitx5-frontend-qt5 \
        x11vnc \
        novnc \
        websockify \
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

COPY start-desktop.sh init-desktop.sh cdp.py /opt/yuki/
RUN chmod 0755 /opt/yuki/start-desktop.sh /opt/yuki/init-desktop.sh /opt/yuki/cdp.py \
    && mkdir -p /home/user/.config/autostart /home/user/.config/fcitx5 /home/user/.vnc \
    && printf '%s\n' \
        '[Desktop Entry]' \
        'Type=Application' \
        'Name=Fcitx 5' \
        'Comment=Start the input method' \
        'Exec=fcitx5 -d' \
        'Terminal=false' \
        'X-GNOME-Autostart-enabled=true' \
        > /home/user/.config/autostart/fcitx5.desktop \
    && printf '%s\n' \
        '[Groups/0]' \
        'Name=Default' \
        'Default Layout=us' \
        'DefaultIM=keyboard-us' \
        '' \
        '[Groups/0/Items/0]' \
        'Name=keyboard-us' \
        'Layout=' \
        '' \
        '[Groups/0/Items/1]' \
        'Name=pinyin' \
        'Layout=' \
        '' \
        '[GroupOrder]' \
        '0=Default' \
        > /home/user/.config/fcitx5/profile \
    && chown -R user:user /home/user/.config /home/user/.vnc

# E2B starts this command when the template is snapshotted. It must keep
# running; x11vnc and Chrome are started later by init-desktop.sh.
CMD ["/opt/yuki/start-desktop.sh"]
