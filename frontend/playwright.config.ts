import { defineConfig, devices } from "@playwright/test"
import { graphFilesModel } from "./e2e/graph-file-fixture"

// The suite drives the real binary against the scripted offline provider, in a
// throwaway data directory. The opt-in API-error spec uses a keyless loopback
// endpoint through the real SDK; the default suite stays on the offline script.
const providerVisibility = process.env.ZWAI_E2E_PROVIDER_VISIBILITY === "1"
const auxiliarySource = process.env.ZWAI_E2E_AUXILIARY_SOURCE === "1"
const imageFixture = process.env.ZWAI_E2E_IMAGE_GENERATION === "1"
const gatewayToolEvents = process.env.ZWAI_E2E_GATEWAY_TOOL_EVENTS === "1"
const reasoningFields = process.env.ZWAI_E2E_REASONING_FIELDS === "1"
const modelReasoning = process.env.ZWAI_E2E_MODEL_REASONING === "1"
const port = Number(process.env.ZWAI_E2E_PORT ?? 8799)
const dataDir = process.env.ZWAI_E2E_DATA_DIR ?? ".e2e-data"
const scheduledAck = process.env.ZWAI_MOCK_SCHEDULE_QUIET === "1"
  ? "off"
  : process.env.ZWAI_MOCK_SCHEDULE_ACK === "always" ? "always" : "once"
const modelAPIError = process.env.ZWAI_E2E_MODEL_API_ERROR === "1"
const workerRoster = process.env.ZWAI_E2E_WORKER_ROSTER === "1"
const scheduleAnswer = process.env.ZWAI_E2E_SCHEDULE_ANSWER === "1"
const quietScheduleTranscript = process.env.ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT === "1"
const workerCompletion = process.env.ZWAI_E2E_WORKER_COMPLETION === "1"
const goalSchedule = process.env.ZWAI_E2E_GOAL_SCHEDULE === "1"
const goalPause = process.env.ZWAI_E2E_GOAL_PAUSE === "1"
const humanWakePolicy = process.env.ZWAI_E2E_HUMAN_WAKE_POLICY === "1"
const memoryReview = process.env.ZWAI_E2E_MEMORY_REVIEW === "1"
const builtinTools = process.env.ZWAI_E2E_BUILTIN_TOOLS === "1"
const workerOwnership = process.env.ZWAI_E2E_SCHEDULE_WORKER_OWNERSHIP === "1"
const generationInterruption = process.env.ZWAI_E2E_GENERATION_INTERRUPTION === "1"
const projectHistory = process.env.ZWAI_E2E_PROJECT_HISTORY === "1"
const mcpProgress = process.env.ZWAI_E2E_MCP_PROGRESS === "1"
const fofaMode = process.env.ZWAI_E2E_FOFA === "1"
const loopbackModel = reasoningFields || modelReasoning || workerCompletion || scheduleAnswer || quietScheduleTranscript || modelAPIError || workerRoster || goalSchedule || goalPause || humanWakePolicy || memoryReview || builtinTools || workerOwnership || generationInterruption || projectHistory || mcpProgress
const seedLocal = fofaMode ? "" : `printf '%s\\n' 'product:' '  mode: local' > ${dataDir}/config.yaml && `

export default defineConfig({
  testDir: "./e2e",
  globalSetup: "./e2e/engine-presence.ts",
  testMatch: quietScheduleTranscript ? "schedule-quiet-transcript.spec.ts" : providerVisibility ? "provider-visibility.spec.ts" : auxiliarySource ? "auxiliary-model-source.spec.ts" : gatewayToolEvents ? "gateway-tool-events.spec.ts" : imageFixture ? "generated-image.spec.ts" : fofaMode ? "product-mode.spec.ts" : mcpProgress ? "mcp-progress.spec.ts" : reasoningFields ? "reasoning-fields.spec.ts" : modelReasoning ? "model-reasoning.spec.ts" : workerCompletion ? "worker-completion.spec.ts" : scheduleAnswer ? "schedule-answer.spec.ts" : generationInterruption ? "generation-interruption.spec.ts" : workerOwnership ? "schedule-worker-ownership.spec.ts" : builtinTools ? "builtin-tools.spec.ts" : memoryReview ? "memory-review.spec.ts" : modelAPIError ? ["api-error.spec.ts", "route-recovery.spec.ts", "transcript-error-retry.spec.ts"] : workerRoster ? "worker-roster-history.spec.ts" : goalPause ? "goal-pause.spec.ts" : goalSchedule ? "goal-schedule.spec.ts" : humanWakePolicy ? "human-wake-policy.spec.ts" : projectHistory ? "project-history.spec.ts" : undefined,
  timeout: 90_000,
  expect: { timeout: 20_000 },
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? "line" : [["list"]],
  use: {
    ...devices["Desktop Chrome"],
    baseURL: `http://127.0.0.1:${port}`,
    viewport: { width: 1440, height: 900 },
    locale: "en-US",
    trace: "retain-on-failure",
    launchOptions: { args: ["--disable-audio-output"] },
  },
  webServer: {
    // The wipe belongs here rather than in globalSetup: Playwright starts the
    // web server first, so a setup hook would delete the directory the server
    // had already opened.
    // Workers pause so wait_agents stays pending long enough to Steer.
    command: providerVisibility
      ? `ZWAI_PROVIDER_VISIBILITY_BROWSER=127.0.0.1:${port} go test ../internal/server -run '^TestProviderVisibilityBrowserFixture$' -count=1 -v`
      : auxiliarySource
      ? `ZWAI_AUXILIARY_SOURCE_BROWSER=127.0.0.1:${port} go test ../internal/server -run '^TestAuxiliarySourceBrowserFixture$' -count=1 -v`
      : gatewayToolEvents
      ? `ZWAI_TOOL_EVENTS_BROWSER_FIXTURE=127.0.0.1:${port} go test ../internal/server -run '^TestGatewayToolEventsBrowserFixture$' -count=1 -v`
      : imageFixture
      ? `ZWAI_IMAGE_BROWSER_FIXTURE=127.0.0.1:${port} go test ../internal/server -run '^TestImageGenerationBrowserFixture$' -count=1 -v`
      : `rm -rf ${dataDir} && mkdir -p ${dataDir} && ${seedLocal}ZWAI_MOCK_WORKER_DELAY_MS=1500 ZWAI_MOCK_SCHEDULE_ACK=${scheduledAck} go run ../cmd/zwai web --addr 127.0.0.1:${port} --no-open ${loopbackModel ? "" : "--mock"} --data-dir ${dataDir}`,
    env: {
      ZWAI_MOCK_GRAPH_FILE_MODEL: graphFilesModel,
      ...(loopbackModel ? { OPENAI_BASE_URL: "", OPENAI_API_KEY: "", OPENAI_MODEL: "" } : {}),
    },
    url: `http://127.0.0.1:${port}/api/meta`,
    // Never reuse: a server left over from a previous run holds an open handle
    // to the database this run just deleted.
    reuseExistingServer: false,
    timeout: 180_000,
    stdout: "pipe",
    stderr: "pipe",
  },
})
