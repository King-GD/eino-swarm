import { mockPairedVoice, mockVoicePairing } from "./mock-speech"

export const MOCK_FLAG = "mock"
const DEFAULT_TICK_MS = 420

export function wantsMock(search = location.search): boolean {
  return new URLSearchParams(search).get(MOCK_FLAG) === "1"
}
export function mockTickMs(search = location.search): number {
  const raw = new URLSearchParams(search).get("tick"), n = raw ? Number(raw) : NaN
  return Number.isFinite(n) && n >= 0 ? n : DEFAULT_TICK_MS
}
export function mockPauseOpenMs(search = location.search): number {
  return new URLSearchParams(search).get("pause") === "open" ? 1200 : 0
}
export function mockPauseClientsMs(search = location.search): number {
  return new URLSearchParams(search).get("pause") === "clients" ? 1200 : 0
}

export const MOCK_HOST = "Walkthrough PC"

/** A saved link the boot path will accept, so the walkthrough starts on the
 *  inbox rather than the scan screen. */
export function mockSavedLink() {
  return {
    hubURL: "http://127.0.0.1:0",
    ticket: MOCK_FLAG,
    hostPub: "A".repeat(43),
    sessionID: "ab".repeat(16),
    fingerprint: "walkthrough",
    label: MOCK_HOST,
    ...(mockPairedVoice() ? {
      gatewayOrigin: location.origin,
      gatewayOwnerID: mockVoicePairing.ownerID,
      gatewayMobileID: mockVoicePairing.mobileID,
    } : {}),
  }
}
