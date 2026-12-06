import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "node:path";

function stripAssetComments(): Plugin {
  return {
    name: "strip-asset-comments",
    generateBundle(_options, bundle) {
      for (const item of Object.values(bundle)) {
        if (item.type === "asset" && typeof item.source === "string" && item.fileName.endsWith(".css")) {
          item.source = item.source.replace(/\/\*[\s\S]*?\*\//g, "");
        }
        if (item.type === "asset" && typeof item.source === "string" && item.fileName.endsWith(".html")) {
          item.source = item.source.replace(/<!--[\s\S]*?-->/g, "");
        }
      }
    },
  };
}

export default defineConfig({
  base: "./",
  plugins: [react(), tailwindcss(), stripAssetComments()],
  esbuild: {
    legalComments: "none",
  },
  build: {
    outDir: path.resolve(__dirname, "../internal/web/web"),
    emptyOutDir: false,
    sourcemap: false,
    cssCodeSplit: false,
    rollupOptions: {
      input: path.resolve(__dirname, "index.html"),
      output: {
        entryFileNames: "app.js",
        chunkFileNames: "chunk-[name].js",
        assetFileNames: (assetInfo) => {
          if (assetInfo.name && assetInfo.name.endsWith(".css")) {
            return "app.css";
          }
          return "asset-[name][extname]";
        },
      },
    },
  },
});
