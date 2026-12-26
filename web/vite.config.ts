import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development /api goes to the Go server (make run).
export default defineConfig({
  plugins: [react()],
  server: { proxy: { "/api": "http://localhost:8080" } },
});
