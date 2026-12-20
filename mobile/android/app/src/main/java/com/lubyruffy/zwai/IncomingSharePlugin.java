package com.lubyruffy.zwai;

import android.content.Intent;
import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;
import java.util.ArrayDeque;
import java.util.UUID;

@CapacitorPlugin(name = "IncomingShare")
public class IncomingSharePlugin extends Plugin {
    // BridgeActivity dispatches both the launch intent and subsequent singleTask
    // deliveries here. Keep the queue across WebView and Activity recreation.
    private static final ArrayDeque<JSObject> pending = new ArrayDeque<>();

    @Override
    protected void handleOnNewIntent(Intent intent) {
        if (!Intent.ACTION_SEND.equals(intent.getAction()) || !"text/plain".equals(intent.getType())
            || (intent.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
        CharSequence value;
        try {
            value = intent.getCharSequenceExtra(Intent.EXTRA_TEXT);
        } catch (RuntimeException malformed) {
            return;
        }
        if (value == null || value.toString().trim().isEmpty()) return;
        JSObject item = new JSObject();
        item.put("id", UUID.randomUUID().toString());
        item.put("text", value.toString());
        synchronized (pending) {
            pending.add(item);
        }
        getActivity().setIntent(new Intent(getActivity(), MainActivity.class));
        notifyListeners("available", new JSObject());
    }

    @PluginMethod
    public void peek(PluginCall call) {
        JSObject result = new JSObject();
        synchronized (pending) {
            if (!pending.isEmpty()) result.put("item", pending.peek());
        }
        call.resolve(result);
    }

    @PluginMethod
    public void finish(PluginCall call) {
        synchronized (pending) {
            if (!pending.isEmpty() && pending.peek().optString("id").equals(call.getString("id"))) pending.remove();
        }
        call.resolve();
    }
}
