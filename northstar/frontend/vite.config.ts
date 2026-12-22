import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";
import tailwind from "@tailwindcss/vite";

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  return {
    plugins: [react(), tailwind()],
    server: { proxy: { "/api": { target: env.DEV_API_PROXY || "http://127.0.0.1:8080", ws: true } }, strictPort: true },
    build: { sourcemap: false, rollupOptions: { output: { manualChunks: {
      charts: ["recharts"], supabase: ["@supabase/supabase-js"],
    } } } },
  };
});
