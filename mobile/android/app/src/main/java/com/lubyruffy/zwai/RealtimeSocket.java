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

/** The ephemeral bearer is never put in a URL, redirect, retry or log. */
final class RealtimeSocket extends WebSocketListener implements RealtimeAudio.Listener {
    interface Events {
        void live();
        void state(JSObject data);
        void ended(String reason);
    }
    private static final OkHttpClient CLIENT = new OkHttpClient.Builder()
        .followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false)
        .pingInterval(15, TimeUnit.SECONDS).build();
    private final Handler main = new Handler(Looper.getMainLooper());
    private final RealtimeProtocol turn = new RealtimeProtocol();
    private final String model;
    private final Events events;
    private final RealtimeAudio audio;
    private final WebSocket socket;
    private String caption = "";
    private boolean initialized, live;
    private volatile boolean closed;
    private int count;
    private volatile boolean muted;
    private final String silence = android.util.Base64.encodeToString(new byte[4800], android.util.Base64.NO_WRAP);

    RealtimeSocket(android.content.Context context, Events events, String url, String ticket, String model) {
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
                        send("{\"type\":\"session.update\",\"session\":{\"type\":\"realtime\",\"output_modalities\":[\"audio\"],\"audio\":{\"input\":{\"format\":{\"type\":\"audio/pcm\",\"rate\":24000}},\"output\":{\"format\":{\"type\":\"audio/pcm\",\"rate\":24000}}}}}");
                    } else if (initialized && !live && name.equals("session.updated")) {
                        try { audio.start(); } catch (RuntimeException e) { failed("microphone"); return; }
                        live = true;
                        events.live();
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
                        turn.done(id);
                        break;
                }
            } catch (Exception ex) { failed("connection"); }
        });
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
