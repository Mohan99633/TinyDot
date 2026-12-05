import { defineConfig } from 'vite'

const backend = 'http://127.0.0.1:8090'

export default defineConfig({
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': {
        target: backend,
        changeOrigin: true,
        configure(proxy) {
          proxy.on('proxyReq', (upstream, request) => {
            // Translate only the Vite origin. Preserve other origins so the API rejects them.
            const origin = request.headers.origin
            if (origin === 'http://' + request.headers.host || origin === 'https://' + request.headers.host) {
              upstream.setHeader('Origin', backend)
            }
          })
        },
      },
    },
  },
})
