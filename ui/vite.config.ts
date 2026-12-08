import { defineConfig, type ProxyOptions } from "vite";
import vue from "@vitejs/plugin-vue";

const goPort = process.env.ASTRALHUB_PORT?.trim() || "18768";
const goTarget = `http://127.0.0.1:${goPort}`;
const devPort = Number(process.env.VITE_PORT || 5173);

function createLoopbackProxy(): ProxyOptions {
  return {
    target: goTarget,
    changeOrigin: true,
    configure(proxy) {
      proxy.on("proxyReq", (proxyReq, req) => {
        const origin = req.headers.origin;
        const allowedOrigins = new Set([
          `http://127.0.0.1:${devPort}`,
          `http://localhost:${devPort}`,
        ]);
        if (origin && !allowedOrigins.has(origin)) {
          // Preserve non-loopback origin so Go middleware rejects it cleanly
          return;
        }
        proxyReq.setHeader("host", `127.0.0.1:${goPort}`);
        if (origin) {
          proxyReq.setHeader("origin", goTarget);
        }
        proxyReq.removeHeader("sec-fetch-site");
      });
    },
  };
}

export default defineConfig({
  plugins: [vue()],
  base: "/",
  server: {
    host: "127.0.0.1",
    port: devPort,
    strictPort: true,
    proxy: {
      "/api": createLoopbackProxy(),
      "/health": createLoopbackProxy(),
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsDir: "assets",
    sourcemap: false,
    target: "es2022",
  },
});
