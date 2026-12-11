import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// Local development only. Production reverse proxy is a later deployment task.
export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1', port: 5176, strictPort: true,
    proxy: { '/api/v1': { target: 'http://127.0.0.1:8080', changeOrigin: false } },
  },
  preview: { host: '127.0.0.1', port: 4176, strictPort: true, proxy: { '/api/v1': { target: 'http://127.0.0.1:8080', changeOrigin: false } } },
});
