# Yuki Landing Page (`frontend/landing`)

Yuki 官方网站单屏 Hero 着陆页（Vite 8 + React 19 + TypeScript 6 + Tailwind CSS v4 + Simple Icons + Lucide React + WebGL 长虹玻璃着色器）。

## 极光背景视频

默认使用远程极光视频作为 WebGL 长虹玻璃着色器纹理，并在加载中或离线时无缝过渡回退为连续极光流体渲染；如需替换为自托管视频，直接给 `<AuroraFlutedStage videoSrc="..." />` 传入自定义地址或本地 `public/` 路径即可。

## 开发与构建

```bash
pnpm --dir frontend/landing install
pnpm --dir frontend/landing dev
pnpm --dir frontend/landing build
pnpm --dir frontend/landing lint
```
