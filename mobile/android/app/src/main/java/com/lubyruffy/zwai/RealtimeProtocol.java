package com.lubyruffy.zwai;

import java.nio.charset.StandardCharsets;
import java.util.HashSet;
import java.net.URI;
import java.net.URLDecoder;

final class RealtimeProtocol {
    static boolean accepts(String url, String ticket, String model) {
        try {
            URI uri = new URI(url);
            String path = uri.getRawPath();
            String query = uri.getRawQuery();
            return "wss".equals(uri.getScheme()) && uri.getHost() != null && uri.getUserInfo() == null &&
                uri.getFragment() == null && ("/v1/realtime".equals(path) || "/client/models/v1/gateway/realtime".equals(path)) &&
                query != null && query.startsWith("model=") && !query.contains("&") &&
                !model.isEmpty() && URLDecoder.decode(query.substring(6), "UTF-8").equals(model) &&
                ticket.matches("ek_[a-f0-9]{64}");
        } catch (Exception e) {
            return false;
        }
    }

    private final HashSet<String> seen = new HashSet<>(), pending = new HashSet<>();
    private boolean enabled;

    boolean negotiate(int toolCount, Object choice) {
        enabled = toolCount == 0 && "auto".equals(choice);
        return enabled;
    }

    boolean enabled() { return enabled; }

    boolean register(String id, String status, String type, String itemStatus, String key) {
        return enabled && acceptsDelta(id) && "completed".equals(status) && "function_call".equals(type) &&
            "completed".equals(itemStatus) && seen.size() < 256 && key.matches("[a-zA-Z0-9_-]{1,128}") &&
            seen.add(key) && pending.add(key);
    }

    boolean consume(String key, String output) {
        return output != null && output.getBytes(StandardCharsets.UTF_8).length <= 8192 && pending.remove(key);
    }

    private String response;
    void created(String id) { response = id.isEmpty() ? null : id; }
    boolean acceptsDelta(String id) { return response != null && response.equals(id); }
    void done(String id) { if (acceptsDelta(id)) response = null; }
    String interrupt() {
        String previous = response;
        response = null;
        return previous;
    }
}
