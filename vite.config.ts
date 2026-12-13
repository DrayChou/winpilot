import { defineConfig } from "vite";
import app from './mygo.config.ts';

export default defineConfig({
  plugins: [{ name:'winpilot-version', transformIndexHtml: html => html.replace('__WINPILOT_VERSION__',app.version!) }],
  server: {
    // The app loads this address during `mygo dev` (devUrl in mygo.json).
    port: 5173,
    strictPort: true,
    // The development app and the packaged builds are not the page's.
    watch: { ignored: ["**/.mygo/**", "**/build/**"] },
  },
});
