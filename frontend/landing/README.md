# Yuki Landing Page (`frontend/landing`)

Yuki 官方网站（`https://yuki.pagefault.app`）单屏 Hero 着陆页（Vite 8 + React 19 + TypeScript 6 + Tailwind CSS v4 + Simple Icons + Lucide React + WebGL 长虹玻璃着色器）。

## 极光背景视频同源代理

着陆页默认请求同源路径 `/video-bg.mp4`，以便 WebGL FBO 着色器零 CORS 限制直接读取视频纹理：

- **本地开发与预览**：[vite.config.ts](vite.config.ts) 已将 `/video-bg.mp4` 反向代理至 `https://static.pagefault.app/video-bg.mp4`；
- **Cloudflare Pages 部署**：[functions/video-bg.mp4.ts](functions/video-bg.mp4.ts) 自动以同源 `https://yuki.pagefault.app/video-bg.mp4` 转发上游视频（完整支持 `Range` 分片与强缓存）；
- **Vercel 部署**：[vercel.json](vercel.json) 已配置同源 Rewrite 转发；
- **Nginx 自托管**：添加 `location = /video-bg.mp4 { proxy_pass https://static.pagefault.app/video-bg.mp4; }` 即可同源加载（未配置代理时亦会自动降级为原生模糊 `<video>` 播放）。

## 开发与构建

```bash
pnpm --dir frontend/landing install
pnpm --dir frontend/landing dev
pnpm --dir frontend/landing build
pnpm --dir frontend/landing lint
```
