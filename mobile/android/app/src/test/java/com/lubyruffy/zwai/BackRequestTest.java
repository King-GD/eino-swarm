package com.lubyruffy.zwai;

import static org.junit.Assert.*;
import org.junit.Test;

public class BackRequestTest {
    @Test
    public void lateRootReplyCannotEndTheNextPressOrCloseADestroyedActivity() {
        BackRequest back = new BackRequest();
        Object expired = back.begin();
        assertNull(back.begin());
        back.cancel();
        Object current = back.begin();
        assertFalse(back.complete(expired));
        assertNull(back.begin());
        assertTrue(back.complete(current));
        assertFalse(back.complete(current));
        Object destroyed = back.begin();
        back.cancel();
        assertFalse(back.complete(destroyed));
        assertFalse(back.complete(null));
    }

    @Test
    public void onlyAnExplicitBooleanFalseAllowsExit() {
        assertTrue(BackRequest.atRoot("false"));
        for (String unknown : new String[]{null, "true", "null", "", "0", "\"false\""}) {
            assertFalse(BackRequest.atRoot(unknown));
        }
    }
}
