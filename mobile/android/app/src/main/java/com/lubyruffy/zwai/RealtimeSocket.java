package com.lubyruffy.zwai;

import android.os.Handler;
import android.os.Looper;
import com.getcapacitor.JSObject;
import java.util.concurrent.TimeUnit;
import okhttp3.OkHttpClient;
import okhttp3.Request;
import okhttp3.Response;
import okhttp3.WebSocket;
import okhttp3.WebSocketListener;
import org.json.JSONObject;
import org.json.JSONArray;

/** The ephemeral bearer is never put in a URL, redirect, retry or log. */
final class RealtimeSocket extends WebSocketListener implements RealtimeAudio.Listener {
    interface Events {
        void live(boolean enabled);
        void function(JSObject item);
        void state(JSObject data);
        void ended(String reason);
    }
    private static final OkHttpClient CLIENT = new OkHttpClient.Builder()
        .followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false)
        .pingInterval(15, TimeUnit.SECONDS).build();
    private final Handler main = new Handler(Looper.getMainLooper());
    private final RealtimeProtocol turn = new RealtimeProtocol();
    private final String model, instructions;
    private final JSONArray tools;
    private final Events events;
    private final RealtimeAudio audio;
    private final WebSocket socket;
    private String caption = "";
    private boolean initialized, live;
    private volatile boolean closed;
    private int count;
    private volatile boolean muted;
    private final String silence = android.util.Base64.encodeToString(new byte[4800], android.util.Base64.NO_WRAP);

    RealtimeSocket(android.content.Context context, Events events, String url, String ticket, String model,
                   String instructions, JSONArray tools) {
        this.instructions = instructions;
        this.tools = tools;
        this.model = model;
        this.events = events;
        this.audio = new RealtimeAudio(context, this);
        Request request = new Request.Builder().url(url).header("Authorization", "Bearer " + ticket).build();
        socket = CLIENT.newWebSocket(request, this);
    }

    boolean live() { return live && !closed; }

    @Override public void onMessage(WebSocket ws, String text) {
        if (closed) return;
        if (text.length() > 1572864) { failed("slow"); return; }
        main.post(() -> {
            if (closed) return;
            try {
                JSONObject event = new JSONObject(text);
                String name = event.getString("type");
                if (name.equals("session.created") || name.equals("session.updated")) {
                    if (!model.equals(event.getJSONObject("session").getString("model"))) { failed("access"); return; }
                    if (!initialized && name.equals("session.created")) {
                        initialized = true;
                        JSONObject info = event.getJSONObject("session");
                        JSONArray remote = info.optJSONArray("tools");
                        JSONObject format = new JSONObject().put("format", new JSONObject().put("type", "audio/pcm").put("rate", 24000));
                        JSONObject config = new JSONObject().put("type", "realtime").put("instructions", instructions)
                            .put("output_modalities", new JSONArray().put("audio"))
                            .put("audio", new JSONObject().put("input", format).put("output", format));
                        if (tools != null && tools.length() > 0 && remote != null && turn.negotiate(remote.length(), info.opt("tool_choice"))) {
                            config.put("tools", tools).put("tool_choice", "auto");
                        }
                        send(new JSONObject().put("type", "session.update").put("session", config).toString());
                    } else if (initialized && !live && name.equals("session.updated")) {
                        try { audio.start(); } catch (RuntimeException e) { failed("microphone"); return; }
                        live = true;
                        events.live(turn.enabled());
                    } else failed("connection");
                    return;
                }
                if (name.equals("error")) { failed("connection"); return; }
                if (!live) return;
                switch (name) {
                    case "input_audio_buffer.speech_started":
                        interrupt();
                        events.state(new JSObject().put("listening", true));
                        break;
                    case "input_audio_buffer.speech_stopped":
                        events.state(new JSObject().put("listening", false));
                        break;
                    case "response.created":
                        turn.created(event.getJSONObject("response").getString("id"));
                        caption = "";
                        events.state(new JSObject().put("caption", caption));
                        break;
                    case "response.output_audio.delta":
                        if (turn.acceptsDelta(event.getString("response_id"))) audio.enqueue(event.getString("delta"));
                        break;
                    case "response.output_audio_transcript.delta":
                        if (turn.acceptsDelta(event.getString("response_id"))) {
                            caption += event.getString("delta");
                            caption = caption.substring(Math.max(0, caption.length() - 1200));
                            events.state(new JSObject().put("caption", caption));
                        }
                        break;
                    case "response.done":
                        JSONObject response = event.getJSONObject("response");
                        String id = response.getString("id");
                        if (turn.acceptsDelta(id) && "cancelled".equals(response.optString("status"))) audio.interrupt();
                        if ("failed".equals(response.optString("status"))) failed("connection");
                        JSONArray output = response.optJSONArray("output");
                        if (turn.enabled() && output != null) {
                            for (int i = 0; i < output.length(); ++i) {
                                JSONObject item = output.optJSONObject(i);
                                if (item == null || !(item.opt("call_id") instanceof String)) continue;
                                String key = item.getString("call_id");
                                if (!turn.register(id, response.optString("status"), item.optString("type"), item.optString("status"), key)) continue;
                                events.function(new JSObject().put("call_id", key).put("name", bounded(item.opt("name"), 64))
                                    .put("arguments", bounded(item.opt("arguments"), 4096)));
                            }
                        }
                        turn.done(id);
                        break;
                }
            } catch (Exception ex) { failed("connection"); }
        });
    }

    private static String bounded(Object raw, int limit) {
        return raw instanceof String && ((String) raw).length() <= limit ? (String) raw : "";
    }

    boolean toolResult(String key, String output) {
        if (!live() || !turn.consume(key, output)) return false;
        JSObject item = new JSObject().put("type", "function_call_output").put("call_id", key).put("output", output);
        send(new JSObject().put("type", "conversation.item.create").put("item", item).toString());
        send("{\"type\":\"response.create\"}");
        return true;
    }

    private void send(String message) {
        if (closed) return;
        if (socket.queueSize() > 2 * 1024 * 1024 || !socket.send(message)) failed("slow");
    }

    @Override public void captured(String data, double level) {
        if (closed) return;
        send("{\"type\":\"input_audio_buffer.append\",\"audio\":\"" + (muted ? silence : data) + "\"}");
        if (++count % 2 == 0) main.post(() -> {
            if (live()) events.state(new JSObject().put("speaking", audio.speaking()).put("level", muted ? 0.0 : level));
        });
    }

    void mute(boolean value) {
        muted = value;
        audio.mute(value);
    }

    void image(String image) {
        if (image == null || socket.queueSize() > 384000 || image.length() > 1398100 || !image.startsWith("data:image/jpeg;base64,")) return;
        send("{\"type\":\"conversation.item.create\",\"item\":{\"type\":\"message\",\"role\":\"user\",\"content\":[{\"type\":\"input_image\",\"image_url\":" + JSONObject.quote(image) + "}]}}");
    }

    void interrupt() {
        String id = turn.interrupt();
        audio.interrupt();
        events.state(new JSObject().put("speaking", false));
        if (id != null) send("{\"type\":\"response.cancel\",\"response_id\":" + JSONObject.quote(id) + "}");
    }

    @Override public void failed(String reason) {
        main.post(() -> { if (!closed) events.ended(reason); });
    }

    @Override public void onFailure(WebSocket ws, Throwable error, Response response) {
        failed(response != null && (response.code() == 401 || response.code() == 403) ? "access" : "connection");
    }

    @Override public void onClosing(WebSocket ws, int code, String reason) {
        ws.close(1000, null);
        failed(code == 1008 ? "access" : code == 1000 ? "ended" : "connection");
    }

    void close() {
        closed = true;
        socket.close(1000, null);
        main.postDelayed(socket::cancel, 2000);
        audio.close();
    }
}
