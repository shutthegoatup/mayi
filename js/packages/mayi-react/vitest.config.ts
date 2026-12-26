import { defineConfig, type ViteUserConfig } from "vitest/config";

const config: ViteUserConfig = defineConfig({
  test: {
    environment: "happy-dom",
    include: ["test/**/*.test.tsx"],
    setupFiles: ["test/cleanup.ts"],
  },
});

export default config;
