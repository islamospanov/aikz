import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// В разработке /api уходит на Go-сервер (make run).
export default defineConfig({
  plugins: [react()],
  server: { proxy: { "/api": "http://localhost:8080" } },
});
