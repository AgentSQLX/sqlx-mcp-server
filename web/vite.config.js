import { defineConfig } from "vite";
export default defineConfig({
  build: {
    outDir: "../internal/webui/assets",
    emptyOutDir: true,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: "react", test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/, priority: 30 },
            // Keep lower-level dependencies in vendor so imports flow from
            // Ant Design to vendor to React, without circular size-based chunks.
            { name: "antd", test: /node_modules[\\/]antd[\\/]/, priority: 20, includeDependenciesRecursively: false },
            { name: "vendor", test: /node_modules[\\/]/, priority: 10 },
          ],
        },
      },
      // antd's ES modules start with "use client", a React Server Components
      // marker that means nothing in this browser-only app. Rolldown warns once
      // per such module and Vite does not filter it. web/src has no directives
      // of its own, so the check has nothing else to report.
      checks: { moduleLevelDirective: false },
    },
  },
});
