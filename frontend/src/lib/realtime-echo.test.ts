import { PlaybackInput } from "./realtime-echo"
import { expect, it, vi } from "vitest"
import { PCMEncoder, Playback, decodePCM } from "./realtime-audio"

function signal(n: number, seed: number) {
  return Float32Array.from({length: n}, () => {
    seed = (1664525 * seed + 1013904223) >>> 0
    return (seed / 2 ** 32 - .5) * .5
  })
}

function duplex(speech?: (pcm: Int16Array) => number) {
  let at = 0
  const audio = {
    currentTime: 0,
    createBuffer: (_: number, n: number) => ({ duration: n / 24000, copyToChannel: vi.fn() }),
    createBufferSource: () => ({ connect: vi.fn(), disconnect: vi.fn(), start: (t: number) => { at = t }, stop: vi.fn() }),
  }
  const playback = new Playback(audio as unknown as AudioContext, vi.fn(), new PlaybackInput(speech))
  const microphone: Float32Array[] = []
  const encoder = new PCMEncoder(24000, data => microphone.push(decodePCM(data)), playback)
  const reply = signal(24000, 12)
  const bytes = new Uint8Array(Int16Array.from(reply, v => v * 32767).buffer)
  playback.push("one", btoa(String.fromCharCode(...bytes)))
  const capture = (pcm: Float32Array, time: number) => { audio.currentTime = at + time; encoder.push(pcm) }
  return { reply, microphone, playback, capture, encoder }
}

it("keeps attenuated, delayed speaker audio out of server VAD while still sending clocked silence", () => {
  const { reply, microphone, capture } = duplex()
  const noise = signal(24000, 210)
  for (let i = 0; i < 8; i++) {
    const leaked = reply.slice(i * 2400 + 5, (i + 1) * 2400 + 5).map((v, j) => -.16 * v + noise[j] * .015)
    capture(leaked, (i + 1) / 10 + .075)
  }
  expect(microphone).toHaveLength(8)
  expect(microphone.every(block => block.every(v => v === 0))).toBe(true)
})

it("rejects a brief knock but preserves the onset of sustained independent speech over playback", () => {
  const { capture, microphone } = duplex()
  const user = signal(2400, 13)
  capture(user, .1)
  capture(new Float32Array(2400), .2)
  expect(microphone).toHaveLength(2)
  expect(microphone.every(block => block.every(v => v === 0))).toBe(true)
  capture(user, .3)
  capture(user, .4)
  expect(microphone).toHaveLength(4)
  expect(microphone[2][0]).toBeCloseTo(user[0], 4)
  expect(microphone[3][0]).toBeCloseTo(user[0], 4)
})

it("drops tentative sound on mute and supports manual interruption without gating later quiet speech", () => {
  const { capture, microphone, encoder, playback } = duplex()
  const user = signal(2400, 62)
  capture(user, .1)
  encoder.silence()
  capture(new Float32Array(2400), .2)
  capture(new Float32Array(2400), .3)
  expect(microphone).toHaveLength(3)
  expect(microphone.every(block => block.every(v => v === 0))).toBe(true)
  playback.interrupt("one")
  capture(user.map(v => v / 100), .4)
  expect(microphone[3][0]).toBeCloseTo(user[0] / 100, 4)
})

it("does not count a click crossing a packet boundary as two speech packets", () => {
  const { capture, microphone } = duplex()
  const knock = signal(2400, 6)
  capture(knock.map((v, i) => i >= 2200 ? v : 0), .2)
  capture(knock.map((v, i) => i < 200 ? v : 0), .3)
  capture(new Float32Array(2400), .4)
  expect(microphone).toHaveLength(3)
  expect(microphone.every(block => block.every(v => v === 0))).toBe(true)
})

it("rejects sustained loud non-speech and accepts a much quieter voice without requiring a transcript", () => {
  const detector = vi.fn(() => .05)
  const { capture, microphone } = duplex(detector)
  for (let i = 1; i <= 4; i++) capture(signal(2400, i + 20), i / 10)
  expect(microphone).toHaveLength(4)
  expect(microphone.every(block => block.every(v => v === 0))).toBe(true)
  detector.mockReturnValue(.95)
  const quiet = signal(2400, 70).map(x => x / 60)
  capture(quiet, .5)
  capture(quiet, .6)
  expect(microphone).toHaveLength(6)
  expect(microphone[4][0]).toBeCloseTo(quiet[0], 4)
  expect(microphone[5][0]).toBeCloseTo(quiet[0], 4)
})

it("keeps recognized speaker echo out of the local speech history", () => {
  const score = vi.fn((_pcm: Int16Array) => .99)
  const { reply, capture, microphone } = duplex(score)
  capture(reply.slice(0, 2400).map(x => x * .16), .175)
  expect(score).toHaveBeenCalledOnce()
  expect(score.mock.calls[0][0].every(x => x === 0)).toBe(true)
  expect(microphone[0].every(x => x === 0)).toBe(true)
})

it("does not send a noise onset in the gap between the first caption and audio", () => {
  const detector = vi.fn().mockReturnValueOnce(.48).mockReturnValue(.02)
  const { playback, microphone, capture } = duplex(detector)
  playback.interrupt("one")
  playback.beginResponse("two")
  for (let i = 0; i < 7; i++) capture(signal(2400, i + 10), .1 * (i + 1))
  expect(microphone).toHaveLength(7)
  expect(microphone.every(packet => packet.every(x => !x))).toBe(true)
  detector.mockReturnValue(.95)
  // Harmonic voiced input. The synthetic uncorrelated noise above must
  // remain distinguishable even if the detector assigns it a high score.
  const voice = Float32Array.from({ length: 2400 }, (_, i) => .12 * Math.cos(i * .045) + .04 * Math.cos(i * .09))
  capture(voice, .8)
  capture(voice, .9)
  expect(microphone[7][0]).toBeCloseTo(voice[0], 4)
  expect(microphone[8][0]).toBeCloseTo(voice[0], 4)
})

it("keeps the idle clock running through persistent non-speech without dropping a quiet voice", () => {
  const detector = vi.fn(() => .02)
  const { playback, microphone, capture } = duplex(detector)
  playback.interrupt("one")
  for (let i = 0; i < 60; i++) capture(signal(2400, i + 10), .1 * (i + 1))
  expect(microphone).toHaveLength(60)
  expect(microphone.every(packet => packet.every(x => !x))).toBe(true)
  const quiet = signal(2400, 75).map(x => x / 100)
  detector.mockReturnValue(.45)
  capture(quiet, 6.1)
  capture(quiet, 6.2)
  expect(microphone[60][0]).toBeCloseTo(quiet[0], 4)
  expect(microphone[61][0]).toBeCloseTo(quiet[0], 4)
})

it("uses the fallback before the first audio and releases it only for the matching reply", () => {
  const { playback, microphone, capture } = duplex()
  playback.interrupt("one")
  playback.beginResponse("next")
  playback.finishResponse("one")
  capture(signal(2400, 2), .1)
  capture(new Float32Array(2400), .2)
  expect(microphone.every(packet => packet.every(x => !x))).toBe(true)
  playback.finishResponse("next")
  capture(signal(2400, 3), .3)
  expect(microphone[2].some(x => !!x)).toBe(true)
})

it("matches speaker echo at capture time even if the UI processes multiple packets late", () => {
  const { capture, reply, microphone, encoder } = duplex(() => .99)
  // Advance the UI clock, keeping a 75 ms acoustic return. A worklet posts
  // the end of its captured block in AudioContext seconds.
  capture(new Float32Array(0), 1.65)
  encoder.push(reply.slice(0, 16800).map(x => x * .16), false, .04 + .7 + .075)
  expect(microphone).toHaveLength(7)
  expect(microphone.every(packet => packet.every(x => !x))).toBe(true)
})

it("rejects a loud broadband onset over weak speaker return even if speech confidence spikes twice", () => {
  const { playback, reply, microphone, capture } = duplex(() => .95)
  playback.beginResponse("one")
  for (let i = 0; i < 4; i++) {
    const noise = signal(2400, 40 + i)
    const mixed = noise.map((v, j) => .25 * v + .015 * reply[i * 2400 + j])
    capture(mixed, (i + 1) / 10 + .075)
  }
  expect(microphone).toHaveLength(4)
  expect(microphone.every(block => block.every(v => !v))).toBe(true)
  const voice = Float32Array.from({ length: 2400 }, (_, i) => .025 * Math.sin(i * .05))
  capture(voice, .575)
  capture(voice, .675)
  expect(microphone[4][30]).toBeCloseTo(voice[30], 4)
  expect(microphone[5][30]).toBeCloseTo(voice[30], 4)
})
