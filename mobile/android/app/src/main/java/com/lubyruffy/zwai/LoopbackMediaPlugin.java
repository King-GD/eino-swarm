package com.lubyruffy.zwai;

import android.os.SystemClock;
import android.util.Base64;
import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;
import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.Closeable;
import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Executors;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.atomic.AtomicBoolean;

@CapacitorPlugin(name = "LoopbackMedia")
public final class LoopbackMediaPlugin extends Plugin {
    private static final String HOST = "127.0.0.1";
    private static final int MAX_CLIENTS = 8;
    private static final int MAX_HEADER = 8192;

    private final ExecutorService writers = Executors.newFixedThreadPool(MAX_CLIENTS);
    private volatile Session session;

    private static final class Session {
        final String token;
        final ServerSocket listener;
        final ConcurrentHashMap<String, Client> clients = new ConcurrentHashMap<>();

        Session(String token, ServerSocket listener) {
            this.token = token;
            this.listener = listener;
        }
    }

    private static final class Client {
        final String id = UUID.randomUUID().toString();
        final Socket socket;
        final AtomicBoolean writing = new AtomicBoolean();
        volatile boolean announced;
        volatile long lastActivity = SystemClock.elapsedRealtime();

        Client(Socket socket) {
            this.socket = socket;
        }
    }

    @PluginMethod
    public synchronized void open(PluginCall call) {
        String token = call.getString("token");
        if (token == null || !token.matches("[0-9a-f]{32}")) {
            call.reject("Invalid media token");
            return;
        }
        stopSession();
        ServerSocket listener = null;
        try {
            listener = new ServerSocket();
            listener.bind(new InetSocketAddress(InetAddress.getByName(HOST), 0));
            Session fresh = new Session(token, listener);
            session = fresh;
            new Thread(() -> accept(fresh), "zwai-media-listener").start();
            call.resolve(new JSObject().put("url", "http://" + HOST + ":" + listener.getLocalPort() + "/" + token));
        } catch (IOException e) {
            dispose(listener);
            call.reject("Could not start media listener");
        }
    }

    private void accept(Session owner) {
        try {
            while (!owner.listener.isClosed()) {
                Socket socket = owner.listener.accept();
                synchronized (this) {
                    if (session == owner && owner.clients.size() < MAX_CLIENTS) {
                        Client client = new Client(socket);
                        owner.clients.put(client.id, client);
                        new Thread(() -> read(owner, client), "zwai-media-client").start();
                    } else {
                        dispose(socket);
                    }
                }
            }
        } catch (IOException e) {
            synchronized (this) {
                if (session == owner) stopSession();
            }
        }
    }

    private void read(Session owner, Client client) {
        try {
            client.socket.setSoTimeout(1000);
            BufferedInputStream input = new BufferedInputStream(client.socket.getInputStream());
            ByteArrayOutputStream header = new ByteArrayOutputStream();
            int ending = 0;
            while (SystemClock.elapsedRealtime() - client.lastActivity < (client.announced ? 35000 : 5000)) {
                int next;
                try {
                    next = input.read();
                } catch (SocketTimeoutException idle) {
                    continue;
                }
                if (next < 0 || client.announced || header.size() == MAX_HEADER) return;
                header.write(next);
                ending = (ending << 8) | next;
                if (ending == 0x0d0a0d0a) {
                    String headers = new String(header.toByteArray(), StandardCharsets.US_ASCII);
                    client.announced = true;
                    client.lastActivity = SystemClock.elapsedRealtime();
                    emit("mediaRequest", owner, client, headers);
                }
            }
        } catch (IOException disconnected) {
            // A new byte-range request may replace an active connection.
        } finally {
            finish(owner, client, true);
        }
    }

    @PluginMethod
    public synchronized void write(PluginCall call) {
        Session owner = session;
        String id = call.getString("id");
        String encoded = call.getString("data");
        Client client = owner != null && id != null && owner.token.equals(call.getString("token"))
            ? owner.clients.get(id) : null;
        if (client == null || !client.announced || encoded == null || encoded.length() > 64 * 1024 ||
                !client.writing.compareAndSet(false, true)) {
            call.reject("Media socket is closed or write is invalid");
            return;
        }
        writers.execute(() -> {
            boolean end = Boolean.TRUE.equals(call.getBoolean("end", false));
            try {
                client.lastActivity = SystemClock.elapsedRealtime();
                client.socket.getOutputStream().write(Base64.decode(encoded, Base64.NO_WRAP));
                if (end) finish(owner, client, false);
                client.writing.set(false);
                call.resolve();
            } catch (IOException | IllegalArgumentException failure) {
                finish(owner, client, true);
                call.reject("Media socket disconnected or write is invalid");
            }
        });
    }

    @PluginMethod
    public synchronized void close(PluginCall call) {
        if (session != null && session.token.equals(call.getString("token"))) stopSession();
        call.resolve();
    }

    @Override
    protected synchronized void handleOnDestroy() {
        stopSession();
        writers.shutdown();
        super.handleOnDestroy();
    }

    private void stopSession() {
        Session owner = session;
        session = null;
        if (owner == null) return;
        dispose(owner.listener);
        for (Client client : owner.clients.values()) finish(owner, client, true);
    }

    private void finish(Session owner, Client client, boolean notify) {
        if (!owner.clients.remove(client.id, client)) return;
        dispose(client.socket);
        if (client.announced && notify) emit("mediaClosed", owner, client, null);
    }

    private void emit(String event, Session owner, Client client, String headers) {
        JSObject data = new JSObject().put("token", owner.token).put("id", client.id);
        if (headers != null) data.put("headers", headers);
        getActivity().runOnUiThread(() -> notifyListeners(event, data));
    }

    private static void dispose(Closeable socket) {
        if (socket == null) return;
        try {
            socket.close();
        } catch (IOException ignored) {
            // The socket has already stopped serving the preview.
        }
    }
}
