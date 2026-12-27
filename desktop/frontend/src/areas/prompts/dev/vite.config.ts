// The prompts dev page's own server, beside another dev server of this
// project: its own dependency cache, any free port.
//   npx vite --config src/areas/prompts/dev/vite.config.ts --port <free> --bypass-lock
import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../../../../", import.meta.url));

export default defineConfig({
  root,
  mode: "mock",
  cacheDir: root + "node_modules/.vite-prompts-dev",
  server: { host: "127.0.0.1", strictPort: true, hmr: { overlay: false } },
  plugins: [svelte({ configFile: root + "svelte.config.js" })],
});
