import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
export default defineConfig({
  plugins: [react()],
  base: "/",
  build: {
    outDir: "../internal/workbench/web",
    emptyOutDir: true,
    rolldownOptions: {
      input: { desktop: "index.html", mobile: "mobile.html" },
      output: {
        codeSplitting: { groups: [
          { name: "shared", minShareCount: 2, priority: 2 },
          { name: "terminal", test: /\/(?:\.generated\/xterm\.mjs|node_modules\/@xterm\/)/, priority: 3 },
          { name: "display", test: /\/\.generated\/novnc\//, priority: 3 },
          { name: "settings", test: /\/src\/(?:settings|proxy-settings|host-plugins)\.jsx$/ },
        ] },
      },
    },
  },
  server: { proxy: { "/api": { target: "http://localhost:17777", ws: true } } },
});
