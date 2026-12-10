import { readFileSync, writeFileSync } from "node:fs"
import path from "node:path"
import react from "@vitejs/plugin-react"
import postcss from "postcss"
import { build, defineConfig, type Plugin } from "vite"
import { taskPanelBuild } from "./task-panel-build"

function inlineCanvasBackground(): Plugin {
  return {
    name: "inline-canvas-background",
    transformIndexHtml() {
      // Put the first-paint tokens in their own low-priority layer so the
      // normal stylesheet owns the cascade once it arrives.
      const layer = postcss.atRule({ name: "layer" })
      const source = path.resolve(__dirname, "src/styles/palettes.css")
      postcss.parse(readFileSync(source, "utf8"), { from: source }).walkDecls("--background", token => {
        if (token.parent?.type === "rule") {
          layer.append(postcss.rule({ selector: token.parent.selector, nodes: [token.clone()] }))
        }
      })
      return [{ tag: "style", children: layer.toString(), injectTo: "head-prepend" }]
    },
  }
}

function keepEmbedSentinel() {
  return {
    name: "keep-embed-sentinel",
    closeBundle() {
      // emptyOutDir wipes this; go:embed all:dist needs the directory to exist
      writeFileSync(path.resolve(__dirname, "dist/.gitkeep"), "")
    },
  }
}

export default defineConfig({
  plugins: [react(), inlineCanvasBackground(), taskPanelBuild(__dirname, build), keepEmbedSentinel()],
  resolve: {
    alias: { "@": path.resolve(__dirname, "./src") },
  },
  server: {
    port: 5173,
    // In dev the Go server runs separately; proxying keeps the app on one
    // origin so the event stream and uploads behave exactly as they do in a
    // build.
    proxy: {
      "/api": {
        target: process.env.ZWAI_BACKEND ?? "http://127.0.0.1:8787",
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    // Sourcemaps would triple the artefact size for no benefit to users.
    sourcemap: false,
  },
})
