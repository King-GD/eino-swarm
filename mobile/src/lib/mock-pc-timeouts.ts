import type { TimeoutSettings } from "./rpc"

export function mockPCTimeouts(scenario: string): TimeoutSettings {
  const settings: TimeoutSettings = {
    agent_timeout_seconds: 600,
    providers: scenario === "empty" ? [] : [
      {
        id: "walkthrough",
        label: "Walkthrough",
        timeout_seconds: 300,
        first_byte_timeout_seconds: 30,
        effective_first_byte_timeout_seconds: 30,
      },
    ],
  }
  if (scenario === "override") {
    settings.model_timeouts = { first_byte_timeout_seconds: 30, stream_idle_timeout_seconds: 120 }
  }
  return settings
}
