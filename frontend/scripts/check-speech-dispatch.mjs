import assert from "node:assert/strict"
import { speechAudioResponse } from "../src/lib/speech-stream.ts"

const encoder = new TextEncoder()
const endings = ["\r", "\n", "\r\n"]
const events = [
  'data: {"type":"speech.audio.delta","audio":"AQI="}',
  'data: {"type":"speech.audio.delta","audio":"AwQ="}',
  'data: {"type":"speech.audio.done"}',
]

function* partitions(tokens) {
  for (let mask = 0; mask < 2 ** (tokens.length - 1); mask++) {
    const chunks = [tokens[0]]
    for (let index = 1; index < tokens.length; index++) {
      if (mask & (1 << (index - 1))) chunks.push("")
      chunks[chunks.length - 1] += tokens[index]
    }
    yield chunks.map((chunk) => encoder.encode(chunk))
  }
}

async function check(chunks, action, stopAfter) {
  const controller = new AbortController()
  const body = new ReadableStream({ start(stream) {
    for (const chunk of chunks) stream.enqueue(chunk)
    stream.close()
  } })
  const response = new Response(body, { headers: { "Content-Type": "text/event-stream" } })
  const audio = await speechAudioResponse(response, controller.signal, 4)
  const iterator = audio.chunks[Symbol.asyncIterator]()
  assert.deepEqual((await iterator.next()).value, new Uint8Array([1, 2]))
  if (stopAfter === 2) assert.deepEqual((await iterator.next()).value, new Uint8Array([3, 4]))
  if (action === "finish") {
    assert.equal((await iterator.next()).done, true)
    return
  }
  if (action === "abort") controller.abort()
  else audio.cancel()
  await assert.rejects(iterator.next(), { name: "AbortError" })
}

let count = 0
for (const first of endings) for (const second of endings) for (const last of endings) {
  const tokens = [first, second, last].flatMap((ending, index) => [events[index], ...ending, ...ending])
  for (const chunks of partitions(tokens)) {
    for (const [action, stopAfter] of [["finish", 2], ["abort", 1], ["cancel", 1], ["abort", 2], ["cancel", 2]]) {
      try {
        await check(chunks, action, stopAfter)
      } catch (cause) {
        const lengths = chunks.map((chunk) => chunk.length)
        throw new Error(JSON.stringify({ first, second, last, lengths, action, stopAfter }), { cause })
      }
      count++
    }
  }
}
assert.equal(count, 276480)
console.log(`${count} speech dispatch traces passed`)
