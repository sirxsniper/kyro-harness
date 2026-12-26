import { defineConfig, type Plugin } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

// The window loads the built files (dist) from the Go binary. `npm run dev`
// serves them on 127.0.0.1:9245 for `wails3 dev`; `npm run mock` serves the
// same page with the mock backend, for work and tests in a plain browser.
//
// A production build never carries the mock: its module is replaced by one
// that refuses (the window always has the real backend).
function noMockInProduction(mode: string): Plugin {
  return {
    name: "kd-no-mock",
    enforce: "pre",
    resolveId(id, importer) {
      if (mode !== "production" || !importer) return null;
      if (/[\/]backend[\/]index\.ts$/.test(importer) && (id === "./mock" || id === "./mock/index")) return "\0kd-no-mock";
      return null;
    },
    load(id) {
      if (id !== "\0kd-no-mock") return null;
      return 'export function mockBackend() { throw new Error("The mock backend is not in production builds."); }';
    },
  };
}

export default defineConfig(({ mode }) => ({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  build: {
    target: "es2022",
    cssCodeSplit: false,
    reportCompressedSize: false,
    chunkSizeWarningLimit: 400,
  },
  plugins: [noMockInProduction(mode), svelte()],
  test: {
    environment: "node",
    include: ["src/**/*.test.ts"],
  },
}));
