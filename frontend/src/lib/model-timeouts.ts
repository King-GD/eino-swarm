const goDuration = String.raw`((?:\d+(?:\.\d+)?(?:ns|[µμ]s|ms|s|m|h))+)`
const firstByteError = new RegExp(`^the model sent no first byte within ${goDuration}$`)
const streamIdleError = new RegExp(
  `^the model sent no data for ${goDuration}(?:; raise the provider request timeout in Settings, or lower thinking)?$`,
)

export const FIRST_BYTE_TIMEOUT_SETTINGS_KEY = "model_timeouts:first_byte_timeout_seconds"
export const STREAM_IDLE_TIMEOUT_SETTINGS_KEY = "model_timeouts:stream_idle_timeout_seconds"

export function firstByteTimeoutDuration(text: string): string | undefined {
  return firstByteError.exec(text)?.[1]
}

export function streamIdleTimeoutDuration(text: string): string | undefined {
  return streamIdleError.exec(text)?.[1]
}

export function firstByteTimeoutSettingsKey(providerId: string): string {
  return providerId ? `first_byte_timeout_seconds:${providerId}` : ""
}
