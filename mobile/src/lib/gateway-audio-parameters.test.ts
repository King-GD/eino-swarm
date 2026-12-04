import { beforeEach, expect, it, vi } from "vitest"
import { gatewayAudioBootstrap } from "../test/gateway-audio"
import { saveGatewaySession, type GatewaySession } from "./gateway-account"
import { discoverGatewayVoiceModels, gatewayVoiceSnapshot, type GatewayAudioParameters } from "./gateway-speech"
import { publishGatewayCapabilities, authoritativeGatewayAudio, GATEWAY_CAPABILITY_REFRESH_EVENT } from "./gateway-capabilities"
import { applyGatewayAudio, gatewayAudioView, saveGatewayAudioPreference } from "./gateway-audio-parameters"
import { gatewaySpeechCall } from "./speech-transport"
import { safeSpeechSnapshot } from "./speech-cache"
const session:GatewaySession={origin:"https://voice.test",token:"agm_"+"a".repeat(64),user:{id:"u",username:"u",approval_status:"approved"},device:{id:"p",expires_at:"2099-01-01T00:00:00Z"}}
const descriptor={version:1,revision:"r1",status:"configured",parameters:{voice:{values:["a","b"],default:"a",configurable:true},response_format:{values:["pcm"],default:"pcm",configurable:false},stream_format:{values:["audio"],default:"audio",configurable:false},speed:{min:0.1,max:10,default:2,configurable:true},max_input_characters:4}}
function setup(){const boot=gatewayAudioBootstrap(session);boot.capabilities!.sources.preset!.capabilities.speech!.audio_parameters_version=1;boot.voice_parameters={"gateway:preset":{speech:descriptor}};publishGatewayCapabilities(session,boot);return boot}
beforeEach(()=>{localStorage.clear();saveGatewaySession(session)})
it("fetches private audio declarations even when a fixed public role already has a default",async()=>{
 const boot=setup(), parameters:GatewayAudioParameters={}
 const read=vi.fn(async()=>[{id:"speech",model_type:"speech",audio:descriptor}])
 expect((await discoverGatewayVoiceModels(boot,read,parameters))["gateway:preset"].speech).toBe("speech")
 expect(read).toHaveBeenCalledWith(boot.models.client_catalog_url)
 expect(parameters["gateway:preset"].speech).toEqual(descriptor)
})
it("scopes explicit preferences and preserves invalid choices instead of changing voice",()=>{
 const boot=setup(),base=gatewayVoiceSnapshot(session,boot)
 const view=gatewayAudioView(session,boot,"gateway:preset","speech","speech")!
 saveGatewayAudioPreference(view,{voice:"b",speed:8})
 const active=applyGatewayAudio(base,session,boot)
 expect(active.output).toMatchObject({ready:true,voice:"b",speed:8,format:"pcm"})
 expect(active.limits.chunk_chars).toBe(4)
 const cached=safeSpeechSnapshot(active)!
 expect(cached.output.audio?.overrides).toEqual({voice:"b",speed:8})
 expect(cached.output.audio?.parameters).toBeUndefined()
 const other={...session,user:{...session.user,id:"other"}}
 expect(gatewayAudioView(other,boot,"gateway:preset","speech","speech")?.overrides).toEqual({})
 expect(gatewayAudioView(session,boot,"gateway:preset","different","speech")?.overrides).toEqual({})
 boot.voice_parameters!["gateway:preset"].speech={...descriptor,revision:"r2",parameters:{...descriptor.parameters,voice:{values:["a"],default:"a",configurable:true}}}
 expect(applyGatewayAudio(base,session,boot).output).toMatchObject({ready:false,reason:"invalid_audio_parameter",audio:{overrides:{voice:"b",speed:8}}})
 saveGatewayAudioPreference(view,{})
 expect(applyGatewayAudio(base,session,boot).output.voice).toBe("a")
})
it("uses the phone's declaration and omits defaults in a real direct request",async()=>{
 const boot=setup(),snapshot=gatewayVoiceSnapshot(session,boot)
 const fetcher=vi.fn<typeof fetch>(async()=>new Response(new Uint8Array([0,1]),{headers:{"Content-Type":"audio/pcm"}}))
 const audio=await gatewaySpeechCall(snapshot,session,"speak","😀好",new AbortController().signal,fetcher)
 expect(JSON.parse(String(fetcher.mock.calls[0][1]?.body))).toEqual({model:"speech",input:"😀好"})
 if(typeof audio!=="string" && "chunks" in audio){for await(const _ of audio.chunks){void _};audio.cancel()}
 expect(authoritativeGatewayAudio({...session,user:{...session.user,id:"other"}},snapshot)).toBeUndefined()
})

it("uses scoped Chinese and English overrides in direct Gateway requests", async () => {
 const boot = setup()
 const voices = { values: ["a", "b", "c"], default: "a", configurable: true }
 boot.voice_parameters!["gateway:preset"].speech = { ...descriptor, parameters: { ...descriptor.parameters, voice: voices } }
 publishGatewayCapabilities(session, boot)
 const raw = gatewayVoiceSnapshot(session, boot)
 const inherited = gatewayAudioView(session, boot, "gateway:preset", "speech", "speech", { voice_zh: "b", voice_en: "c" })!
 const snapshot = safeSpeechSnapshot({ ...raw, output: { ...raw.output, audio: inherited } })!
 const fetcher = vi.fn<typeof fetch>(async () => new Response(new Uint8Array([0, 1]), { headers: { "Content-Type": "audio/pcm" } }))
 const signal = new AbortController().signal
 const speak = async (text: string, language?: "zh" | "en") => {
  const audio = await gatewaySpeechCall(snapshot, session, "speak", text, signal, fetcher, language)
  if (typeof audio === "string" || !("chunks" in audio)) throw new Error("Expected PCM stream")
  audio.cancel()
 }
 await speak("你好", "zh")
 await speak("Read", "en")
 await speak("123")
 saveGatewayAudioPreference(inherited, { voice: "b", voice_zh: "a" })
 await speak("Talk", "en")
 const requests = fetcher.mock.calls.map(([, init]) => JSON.parse(String(init?.body)))
 expect(requests).toEqual([
  { model: "speech", input: "你好", voice: "b" }, { model: "speech", input: "Read", voice: "c" },
  { model: "speech", input: "123" }, { model: "speech", input: "Talk", voice: "b" },
 ])
 boot.voice_parameters!["gateway:preset"].speech = {
  ...descriptor, revision: "fixed", parameters: { ...descriptor.parameters, voice: { ...voices, configurable: false } },
 }
 publishGatewayCapabilities(session, boot)
 await expect(speak("你好", "zh")).rejects.toMatchObject({ code: "invalid_audio_parameter" })
 expect(fetcher).toHaveBeenCalledTimes(4)
 saveGatewayAudioPreference(inherited, {})
 await speak("你好", "zh")
 expect(JSON.parse(String(fetcher.mock.lastCall?.[1]?.body))).toEqual({ model: "speech", input: "你好" })
})

it.each(["invalid_audio_parameter","audio_parameters_changed"])("refreshes on %s without replaying the request",async code=>{
 const boot=setup(),snapshot=gatewayVoiceSnapshot(session,boot),refresh=vi.fn()
 window.addEventListener(GATEWAY_CAPABILITY_REFRESH_EVENT,refresh)
 try {
  const fetcher=vi.fn<typeof fetch>(async()=>new Response(JSON.stringify({error:{code,message:"private"}}),{status:409}))
  await expect(gatewaySpeechCall(snapshot,session,"speak","ok",new AbortController().signal,fetcher)).rejects.toMatchObject({code:"invalid_audio_parameter",message:"invalid_audio_parameter"})
  expect(fetcher).toHaveBeenCalledOnce();expect(refresh).toHaveBeenCalledOnce()
 } finally {window.removeEventListener(GATEWAY_CAPABILITY_REFRESH_EVENT,refresh)}
})

it("does not replace an invalid PC choice with automatic gateway defaults",async()=>{
 const {selectPhoneSpeech}=await import("./phone-speech-selection")
 const boot=setup(),automatic=applyGatewayAudio(gatewayVoiceSnapshot(session,boot),session,boot)
 const preferred={...automatic,output:{...automatic.output,ready:false,reason:"invalid_audio_parameter",audio:{...automatic.output.audio!,overrides:{voice:"gone"}}}}
 const chosen=selectPhoneSpeech(automatic,preferred,false,true,()=>true)
 expect(chosen.snapshot!.output.audio?.overrides).toEqual({voice:"gone"})
 expect(authoritativeGatewayAudio(session,chosen.snapshot!)!.output.ready).toBe(false)
 const view=gatewayAudioView(session,boot,"gateway:preset","speech","speech")!
 saveGatewayAudioPreference(view,{voice:"b"})
 delete boot.voice_parameters
 publishGatewayCapabilities(session,boot)
 expect(authoritativeGatewayAudio(session,automatic)!.output).toMatchObject({ready:false,audio:{overrides:{voice:"b"}}})
})

it("applies the gateway upload limit only to the recording, not to the recognized JSON text",async()=>{
 const boot=setup()
 boot.capabilities!.sources.preset!.capabilities.transcription!.audio_parameters_version=1
 boot.voice_parameters!["gateway:preset"].transcription={version:1,revision:"asr-r1",status:"configured",parameters:{language:{values:["en","zh"],default:"zh",configurable:true},response_format:{values:["json"],default:"json",configurable:false},max_file_bytes:512}}
 publishGatewayCapabilities(session,boot)
 const snapshot=gatewayVoiceSnapshot(session,boot)
 const bytes=new Uint8Array(364),header=new DataView(bytes.buffer)
 const ascii=(at:number,value:string)=>{bytes.set(new TextEncoder().encode(value),at)}
 ascii(0,"RIFF"); header.setUint32(4,356,true)
 ascii(8,"WAVEfmt "); header.setUint32(16,16,true)
 header.setUint16(20,1,true); header.setUint16(22,1,true)
 header.setUint32(24,16000,true); header.setUint32(28,32000,true)
 header.setUint16(32,2,true); header.setUint16(34,16,true)
 ascii(36,"data"); header.setUint32(40,320,true)
 const text="recognized ".repeat(200)
 const fetcher=vi.fn<typeof fetch>(async()=>new Response(JSON.stringify({text}),{headers:{"Content-Type":"application/json"}}))
 await expect(gatewaySpeechCall(snapshot,session,"transcribe",new Blob([bytes],{type:"audio/wav"}),new AbortController().signal,fetcher)).resolves.toBe(text)
 const fields=fetcher.mock.calls[0][1]?.body as FormData
 expect(fields.get("model")).toBe("transcription");expect(fields.has("language")).toBe(false);expect(fields.has("response_format")).toBe(false)
 expect((fields.get("file") as File).size).toBe(bytes.length)
 await expect(gatewaySpeechCall(snapshot,session,"transcribe",new Blob([new Uint8Array(513)],{type:"audio/wav"}),new AbortController().signal,fetcher)).rejects.toMatchObject({code:"too_large"})
 expect(fetcher).toHaveBeenCalledOnce()
})
