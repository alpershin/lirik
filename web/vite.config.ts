import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

const api = process.env.LIRIK_API ?? 'http://127.0.0.1:8740'

export default defineConfig({
  plugins: [svelte()],
  server: { host: true, proxy: { '/api': api, '/nowplaying/': api } },
  build: { outDir: 'dist', emptyOutDir: true, target: 'es2022', rollupOptions: { input: { index: 'index.html', nowplaying: 'nowplaying.html' } } },
})
