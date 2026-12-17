package com.lubyruffy.zwai;

import static org.junit.Assert.*;

import android.app.Activity;
import android.app.Instrumentation;
import android.app.UiAutomation;
import android.content.Intent;
import android.graphics.Bitmap;
import android.graphics.Rect;
import android.os.SystemClock;
import android.view.InputDevice;
import android.view.MotionEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.webkit.WebView;
import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;
import java.io.File;
import java.io.FileOutputStream;
import java.util.ArrayDeque;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import org.junit.Test;
import org.junit.runner.RunWith;

/** A disposable package selects the Linux, Mac or Windows host-update fixture before the app loads. */
@RunWith(AndroidJUnit4.class)
public class HostUpdateTest {
    private final Instrumentation instrumentation = InstrumentationRegistry.getInstrumentation();
    private final UiAutomation ui = instrumentation.getUiAutomation();

    @Test
    public void pairedLinuxHostCompletesOnlyAfterReconnect() throws Exception {
        checkHostUpdate(false, "1.2.3 → 1.2.4");
    }

    @Test
    public void pairedMacHostUpdateFromMenu() throws Exception {
        checkHostUpdate(true, "1.2.3 → 1.2.4");
    }

    @Test
    public void pairedWindowsHostUpdateFromMenu() throws Exception {
        checkHostUpdate(true, "1.2.3 → 1.3.0");
    }

    private void checkHostUpdate(boolean manual, String versions) throws Exception {
        Intent intent = instrumentation.getTargetContext().getPackageManager()
            .getLaunchIntentForPackage(instrumentation.getTargetContext().getPackageName());
        assertNotNull(intent);
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
        Activity activity = instrumentation.startActivitySync(intent);
        assertTrue(activity instanceof MainActivity);
        try {
            String offer = "Update available on Walkthrough PC · " + versions;
            if (manual) {
                waitForFrame(activity, "Stop");
                ui.waitForIdle(300, 3000);
                screenshot("before-menu");
                tap(waitFor("Back"));
                tap(waitFor("Menu"));
                assertNull("This case requires a manual check", find(offer));
                tap(waitFor("Check this host for updates"));
            }
            waitFor(offer);
            tap(waitFor("Update this host"));
            waitFor("Update Walkthrough PC?");
            waitForFrame(activity, versions);
            ui.waitForIdle(300, 3000);
            assertNotNull("The confirmation must stay open", find("Confirm update"));
            screenshot("confirmation");
            tap(waitFor("Confirm update"));
            waitForFrame(activity, "Waiting for the host to finish restoring…");
            assertNull("The new version has not finished restoring", find("Host update complete"));
            screenshot("restoring");
            waitForFrame(activity, "Host update complete");
            ui.waitForIdle(300, 3000);
            assertNotNull("Completion must still be visible after the compositor catches up", find("Host update complete"));
            screenshot("completed");
        } catch (Exception | AssertionError failure) {
            try { screenshot("failure"); }
            catch (Exception evidenceFailure) { failure.addSuppressed(evidenceFailure); }
            throw failure;
        } finally {
            instrumentation.runOnMainSync(activity::finish);
        }
    }

    // Accessibility can already report the next stage while the screenshot
    // still shows the previous one. Wait for WebView to commit the observed
    // state and give it a draw between two animation callbacks.
    private void waitForFrame(Activity activity, String label) throws InterruptedException {
        waitFor(label);
        CountDownLatch frame = new CountDownLatch(1);
        instrumentation.runOnMainSync(() -> {
            WebView view = ((MainActivity) activity).getBridge().getWebView();
            view.postVisualStateCallback(SystemClock.uptimeMillis(), new WebView.VisualStateCallback() {
                @Override public void onComplete(long requestId) {
                    view.invalidate();
                    view.postOnAnimation(() -> view.postOnAnimation(frame::countDown));
                }
            });
        });
        assertTrue("WebView did not render " + label, frame.await(5, TimeUnit.SECONDS));
        assertNotNull("Captured state no longer shows " + label, find(label));
    }

    private AccessibilityNodeInfo waitFor(String label) {
        long deadline = SystemClock.uptimeMillis() + 18000;
        do {
            AccessibilityNodeInfo node = find(label);
            if (node != null) return node;
            SystemClock.sleep(100);
        } while (SystemClock.uptimeMillis() < deadline);
        throw new AssertionError("The packaged app did not reach " + label);
    }

    private AccessibilityNodeInfo find(String label) {
        ArrayDeque<AccessibilityNodeInfo> nodes = new ArrayDeque<>();
        AccessibilityNodeInfo root = ui.getRootInActiveWindow();
        if (root != null) nodes.add(root);
        while (!nodes.isEmpty()) {
            AccessibilityNodeInfo node = nodes.remove();
            if (node.isVisibleToUser() && (label.equals(String.valueOf(node.getText())) ||
                label.equals(String.valueOf(node.getContentDescription())))) return node;
            for (int index = 0; index < node.getChildCount(); index++) {
                AccessibilityNodeInfo child = node.getChild(index);
                if (child != null) nodes.add(child);
            }
        }
        return null;
    }

    private void tap(AccessibilityNodeInfo node) {
        assertEquals(instrumentation.getTargetContext().getPackageName(), String.valueOf(node.getPackageName()));
        assertTrue(node.isVisibleToUser() && node.isEnabled() && node.isClickable());
        Rect bounds = new Rect();
        node.getBoundsInScreen(bounds);
        assertFalse(bounds.isEmpty());
        // One instantaneous tap. Waiting for DOWN before timestamping UP can
        // turn a slow emulator's input dispatch into a WebView long press.
        long start = SystemClock.uptimeMillis();
        for (int action : new int[]{MotionEvent.ACTION_DOWN, MotionEvent.ACTION_UP}) {
            MotionEvent event = MotionEvent.obtain(start, start, action,
                bounds.centerX(), bounds.centerY(), 0);
            event.setSource(InputDevice.SOURCE_TOUCHSCREEN);
            try {
                assertTrue("The touch must reach the app", ui.injectInputEvent(event, action == MotionEvent.ACTION_UP));
            } finally {
                event.recycle();
            }
        }
    }

    private void screenshot(String phase) throws Exception {
        File directory = new File(instrumentation.getTargetContext().getExternalFilesDir(null), "host-update");
        assertTrue(directory.isDirectory() || directory.mkdirs());
        Bitmap bitmap = ui.takeScreenshot();
        assertNotNull(bitmap);
        try (FileOutputStream stream = new FileOutputStream(new File(directory, phase + ".png"))) {
            assertTrue(bitmap.compress(Bitmap.CompressFormat.PNG, 100, stream));
        } finally {
            bitmap.recycle();
        }
    }
}
