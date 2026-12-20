package com.lubyruffy.zwai;

import static org.junit.Assert.*;

import android.app.Instrumentation;
import android.app.UiAutomation;
import android.content.Intent;
import android.os.SystemClock;
import android.view.accessibility.AccessibilityNodeInfo;
import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;
import java.util.ArrayList;
import org.junit.Test;
import org.junit.runner.RunWith;

/** English walkthrough package with mock=1 and tick=0 on an isolated device. */
@RunWith(AndroidJUnit4.class)
public class IncomingShareTest {
    private final Instrumentation test = InstrumentationRegistry.getInstrumentation();
    private final UiAutomation ui = test.getUiAutomation();

    private Intent share(String text) {
        Intent intent = new Intent(Intent.ACTION_SEND).setType("text/plain")
            .setPackage(test.getTargetContext().getPackageName())
            .putExtra(Intent.EXTRA_TEXT, text).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        assertNotNull(intent.resolveActivity(test.getTargetContext().getPackageManager()));
        return intent;
    }

    private AccessibilityNodeInfo find(String label) {
        long end = SystemClock.uptimeMillis() + 15000;
        do {
            AccessibilityNodeInfo root = ui.getRootInActiveWindow();
            if (root != null) {
                // Walk virtual WebView children, including editable values.
                ArrayList<AccessibilityNodeInfo> nodes = new ArrayList<>();
                nodes.add(root);
                for (int i = 0; i < nodes.size(); i++) {
                    AccessibilityNodeInfo node = nodes.get(i);
                    for (int j = 0; j < node.getChildCount(); j++) {
                        AccessibilityNodeInfo child = node.getChild(j);
                        if (child != null) nodes.add(child);
                    }
                    if (node.isVisibleToUser() && node.getText() != null && label.contentEquals(node.getText())) return node;
                }
            }
            SystemClock.sleep(100);
        } while (SystemClock.uptimeMillis() < end);
        throw new AssertionError("Missing " + label);
    }

    private void tap(String label) {
        assertTrue(find(label).performAction(AccessibilityNodeInfo.ACTION_CLICK));
    }

    @Test
    public void receiveAndRememberProject() {
        test.startActivitySync(share("https://example.org/first").addFlags(Intent.FLAG_ACTIVITY_CLEAR_TASK));
        find("https://example.org/first");
        assertTrue(find("Walkthrough PC").isChecked());
        String project = find("Field notes").isChecked() ? "Platform" : "Field notes";
        tap(project);
        tap("Send");
        find("Open conversation");
        tap("Close");
        test.getTargetContext().startActivity(share("second message"));
        find("second message");
        assertTrue(find(project).isChecked());
        tap("Discard");
    }
}
