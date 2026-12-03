import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

const VIDEO_PROXY = {
  '/video-bg.mp4': {
    target: 'https://static.pagefault.app',
    changeOrigin: true,
  },
};

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: VIDEO_PROXY,
  },
  preview: {
    proxy: VIDEO_PROXY,
  },
});
