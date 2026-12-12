package com.lubyruffy.zwai;

final class BackRequest {
    private Object pending;

    Object begin() {
        if (pending != null) return null;
        pending = new Object();
        return pending;
    }

    void cancel() {
        pending = null;
    }

    boolean complete(Object request) {
        if (request == null || request != pending) return false;
        pending = null;
        return true;
    }

    static boolean atRoot(String result) {
        return "false".equals(result);
    }
}
