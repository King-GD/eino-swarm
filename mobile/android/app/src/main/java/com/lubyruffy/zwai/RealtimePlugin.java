package com.lubyruffy.zwai;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.media.projection.MediaProjectionManager;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import androidx.activity.result.ActivityResult;
import com.getcapacitor.JSObject;
import com.getcapacitor.PermissionState;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.ActivityCallback;
import com.getcapacitor.annotation.CapacitorPlugin;
import com.getcapacitor.annotation.Permission;
import com.getcapacitor.annotation.PermissionCallback;

@CapacitorPlugin(name = "Realtime", permissions = {
    @Permission(alias = "voice", strings = {Manifest.permission.RECORD_AUDIO}),
    @Permission(alias = "notice", strings = {Manifest.permission.POST_NOTIFICATIONS})
})
public final class RealtimePlugin extends Plugin implements RealtimeSocket.Events {
    private final Handler main = new Handler(Looper.getMainLooper());
    private String id;
    private RealtimeSocket socket;
    private RealtimeScreen screen;
    private PluginCall picking;
    private long heartbeat;
    private boolean background;
    private boolean listening;
    private String caption = "";

    private boolean owner(PluginCall call) {
        return id != null && call != null && id.equals(call.getString("id"));
    }

    @PluginMethod public void prepare(PluginCall call) {
        main.post(() -> {
            String key = call.getString("id", "");
            if (id != null || background || !key.matches("[a-f0-9]{32}")) { call.reject("connection"); return; }
            id = key;
            if (getPermissionState("voice") == PermissionState.GRANTED) allowed(call);
            else requestPermissionForAlias("voice", call, "allowed");
        });
    }

    @PermissionCallback private void allowed(PluginCall call) {
        if (call == null) return;
        if (!owner(call)) { call.reject("ended"); return; }
        if (getPermissionState("voice") != PermissionState.GRANTED || background) {
            end(null);
            call.reject("permission");
            return;
        }
        heartbeat = SystemClock.elapsedRealtime();
        main.postDelayed(tick, 1000);
        call.resolve();
    }

    @PluginMethod public void connect(PluginCall call) {
        main.post(() -> {
            String url = call.getString("url", "");
            String ticket = call.getString("ticket", "");
            String model = call.getString("model", "");
            if (!owner(call) || socket != null || background || getPermissionState("voice") != PermissionState.GRANTED ||
                !RealtimeProtocol.accepts(url, ticket, model)) { call.reject("access"); return; }
            try {
                socket = new RealtimeSocket(getContext(), this, url, ticket, model, call.getString("instructions"), call.getArray("tools"));
                call.resolve();
            } catch (RuntimeException error) { call.reject("connection"); }
        });
    }

    private interface Command { void run(); }
    private void active(PluginCall call, Command command) {
        main.post(() -> {
            if (!owner(call) || socket == null || !socket.live()) { call.reject("ended"); return; }
            try { command.run(); }
            catch (RuntimeException e) { call.reject("device"); end("device"); }
        });
    }

    @PluginMethod public void mute(PluginCall call) {
        active(call, () -> { socket.mute(call.getBoolean("muted", true)); call.resolve(); });
    }

    @PluginMethod public void interrupt(PluginCall call) {
        active(call, () -> { socket.interrupt(); call.resolve(); });
    }

    @PluginMethod public void toolResult(PluginCall call) {
        active(call, () -> {
            if (socket.toolResult(call.getString("callId"), call.getString("output"))) call.resolve();
            else call.reject("access");
        });
    }

    @PluginMethod public void image(PluginCall call) {
        active(call, () -> {
            if (!background) socket.image(call.getString("image"));
            call.resolve();
        });
    }

    @PluginMethod public void heartbeat(PluginCall call) {
        main.post(() -> {
            if (!owner(call)) { call.reject("ended"); return; }
            heartbeat = SystemClock.elapsedRealtime();
            call.resolve();
        });
    }

    @PluginMethod public void startScreen(PluginCall call) {
        active(call, () -> {
            if (background || picking != null || screen != null) { call.reject("media"); return; }
            picking = call;
            try {
                main.postDelayed(() -> { if (picking == call) stopSharing(); }, 90000);
                // The end action in the notification shade is optional. Only
                // ask at the user's first deliberate request to share a screen.
                if (Build.VERSION.SDK_INT >= 33 && getPermissionState("notice") == PermissionState.PROMPT) {
                    requestPermissionForAlias("notice", call, "chooseScreen");
                } else chooseScreen(call);
            } catch (RuntimeException e) { stopSharing(); }
        });
    }

    @PermissionCallback private void chooseScreen(PluginCall call) {
        if (!owner(call) || picking != call) return;
        if (background || socket == null || !socket.live()) { stopSharing(); return; }
        try {
            MediaProjectionManager manager = getContext().getSystemService(MediaProjectionManager.class);
            startActivityForResult(call, manager.createScreenCaptureIntent(), "screenGrant");
        } catch (RuntimeException e) { stopSharing(); }
    }

    @ActivityCallback private void screenGrant(PluginCall call, ActivityResult result) {
        if (!owner(call) || picking != call) return;
        Intent data = result.getData();
        if (data == null || result.getResultCode() != Activity.RESULT_OK || socket == null || !socket.live()) {
            stopSharing();
            return;
        }
        try {
            RealtimeShareService.start(getContext(), id, () -> {
                if (!owner(call) || picking != call) return;
                screen = new RealtimeScreen(getContext(), () -> {
                    if (!owner(call) || screen == null) return;
                    stopSharing();
                    if (background) end("ended");
                    else send("screenEnded", new JSObject());
                });
                try {
                    screen.open(data);
                    picking = null;
                    call.resolve();
                } catch (RuntimeException e) { stopSharing(); }
            }, () -> { if (owner(call)) end("ended"); });
        } catch (RuntimeException e) { stopSharing(); }
    }

    @PluginMethod public void frame(PluginCall call) {
        active(call, () -> {
            if (screen == null) { call.reject("media"); return; }
            JSObject value = new JSObject();
            String image = screen.frame();
            if (image != null && !background) value.put("image", image);
            call.resolve(value);
        });
    }

    @PluginMethod public void stopScreen(PluginCall call) {
        main.post(() -> {
            if (owner(call)) {
                stopSharing();
                if (background) end("ended");
            }
            call.resolve();
        });
    }

    private void stopSharing() {
        if (picking != null) {
            picking.reject("media");
            picking = null;
        }
        if (screen != null) {
            RealtimeScreen active = screen;
            screen = null;
            active.close();
        }
        if (id != null) RealtimeShareService.finish(getContext(), id);
    }

    private final Runnable tick = new Runnable() {
        @Override public void run() {
            if (id == null) return;
            if (background && screen != null && socket != null && socket.live()) {
                socket.image(screen.frame());
            } else if (picking == null && (background || SystemClock.elapsedRealtime() - heartbeat > 15000)) {
                end("ended");
                return;
            }
            main.postDelayed(this, 1000);
        }
    };

    private void send(String type, JSObject value) {
        if (id != null) notifyListeners("call", value.put("type", type).put("id", id));
    }

    @Override public void state(JSObject value) {
        if (value.has("caption")) caption = value.optString("caption");
        if (value.has("listening")) listening = value.optBoolean("listening");
        if (!background) send("state", value);
    }

    @Override public void live(boolean enabled) { send("live", new JSObject().put("toolsEnabled", enabled)); }
    @Override public void function(JSObject item) { send("function", item); }
    @Override public void ended(String reason) { end(reason); }

    private void end(String reason) {
        if (id == null) return;
        main.removeCallbacks(tick);
        if (reason != null) send("ended", new JSObject().put("error", reason));
        stopSharing();
        if (socket != null) {
            socket.close();
            socket = null;
        }
        listening = false;
        caption = "";
        id = null;
    }

    @PluginMethod public void close(PluginCall call) {
        main.post(() -> { if (owner(call)) end(null); call.resolve(); });
    }

    @Override protected void handleOnStop() {
        background = true;
        if (screen == null && picking == null) end("ended");
        else if (screen != null) send("background", new JSObject());
    }
    @Override protected void handleOnResume() {
        heartbeat = SystemClock.elapsedRealtime();
        background = false;
        if (socket != null && socket.live()) state(new JSObject().put("listening", listening).put("caption", caption));
    }
    @Override protected void handleOnDestroy() { end(null); }
}
