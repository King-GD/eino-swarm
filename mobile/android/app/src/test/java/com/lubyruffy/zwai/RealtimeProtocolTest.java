package com.lubyruffy.zwai;

import org.junit.Test;
import static org.junit.Assert.*;

public class RealtimeProtocolTest {
    @Test public void completedToolsRequireNegotiationAndSingleUse() {
        RealtimeProtocol turn = new RealtimeProtocol();
        turn.created("one");
        assertFalse(turn.register("one", "completed", "function_call", "completed", "id"));
        assertFalse(turn.negotiate(1, "auto"));
        assertFalse(turn.negotiate(0, "none"));
        assertTrue(turn.negotiate(0, "auto"));
        assertFalse(turn.register("one", "cancelled", "function_call", "completed", "id"));
        assertFalse(turn.register("one", "completed", "function_call", "in_progress", "id"));
        assertFalse(turn.register("old", "completed", "function_call", "completed", "id"));
        assertTrue(turn.register("one", "completed", "function_call", "completed", "id"));
        turn.done("one");
        assertFalse(turn.consume("other", "ok"));
        assertFalse(turn.consume("id", "好".repeat(3000)));
        assertTrue(turn.consume("id", "ok"));
        assertFalse(turn.consume("id", "ok"));
        turn.created("two");
        assertFalse(turn.register("two", "completed", "function_call", "completed", "id"));
    }

    @Test public void acceptScopedTicketsOnly() {
        String ticket = "ek_" + new String(new char[64]).replace('\0', 'a');
        String url = "wss://gate.test/v1/realtime?model=org%2Fvoice";
        assertTrue(RealtimeProtocol.accepts(url, ticket, "org/voice"));
        assertTrue(RealtimeProtocol.accepts(url.replace("/v1/", "/client/models/v1/gateway/"), ticket, "org/voice"));
        for (String other : new String[] {url.replace("wss:", "ws:"), url + "#fragment", url + "&token=x", url.replace("gate", "a@gate"), url.replace("realtime", "models"), url + "&model=x", url.replace("/v1/", "/../v1/")}) {
            assertFalse(RealtimeProtocol.accepts(other, ticket, "org/voice"));
        }
        assertFalse(RealtimeProtocol.accepts(url, ticket, "unauthorized"));
        assertFalse(RealtimeProtocol.accepts(url, "long-lived", "org/voice"));
    }

    @Test public void refusesCancelledOrLateDeltasAndCanListenWhileSpeaking() {
        RealtimeProtocol turn = new RealtimeProtocol();
        assertFalse(turn.acceptsDelta("a"));
        turn.created("a");
        assertTrue(turn.acceptsDelta("a"));
        assertEquals("a", turn.interrupt());
        assertFalse(turn.acceptsDelta("a"));
        assertNull(turn.interrupt());
        turn.created("b");
        assertFalse(turn.acceptsDelta("a"));
        assertTrue(turn.acceptsDelta("b"));
        turn.done("a");
        assertTrue(turn.acceptsDelta("b"));
        turn.done("b");
        assertFalse(turn.acceptsDelta("b"));
    }
}
