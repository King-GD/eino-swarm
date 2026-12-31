package com.lubyruffy.zwai;

import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.webkit.WebView;
import androidx.activity.OnBackPressedCallback;
import com.getcapacitor.BridgeActivity;

public class MainActivity extends BridgeActivity {

    private static final long BACK_RESULT_MS = 500;

    private final Handler backHandler = new Handler(Looper.getMainLooper());
    private final BackRequest back = new BackRequest();
    private final Runnable clearBackInFlight = back::cancel;

    @Override
    public void onCreate(Bundle savedInstanceState) {
        // Before the bridge starts, or the page's install() never finds it.
        registerPlugin(AppUpdatePlugin.class);
        registerPlugin(IncomingSharePlugin.class);
        registerPlugin(StreamBodyPlugin.class);
        registerPlugin(RealtimePlugin.class);
        registerPlugin(PairlinkLANPlugin.class);
        registerPlugin(FileSavePlugin.class);
        registerPlugin(LoopbackMediaPlugin.class);
        super.onCreate(savedInstanceState);
        // Conversation and add-PC are React state, not WebView history.
        // Activity's default back finishes the task from those screens.
        // The page hook pops one layer; false is the inbox or scan screen.
        getOnBackPressedDispatcher()
            .addCallback(
                this,
                new OnBackPressedCallback(true) {
                    @Override
                    public void handleOnBackPressed() {
                        WebView webView = getBridge() == null ? null : getBridge().getWebView();
                        if (webView == null) return;
                        Object request = back.begin();
                        if (request == null) return;
                        // evaluateJavascript can drop the callback if the page
                        // is torn down. Without this, one lost result leaves
                        // a pending request and the key never works again.
                        backHandler.removeCallbacks(clearBackInFlight);
                        backHandler.postDelayed(clearBackInFlight, BACK_RESULT_MS);
                        try {
                            webView.evaluateJavascript(
                                "(function(){try{var fn=window.__zwaiAndroidBack;return typeof fn!=='function'||fn()!==false}catch(e){return true}})()",
                                value -> {
                                    if (!back.complete(request)) return;
                                    backHandler.removeCallbacks(clearBackInFlight);
                                    if (BackRequest.atRoot(value)) leaveApp(this);
                                }
                            );
                        } catch (RuntimeException ex) {
                            if (back.complete(request)) backHandler.removeCallbacks(clearBackInFlight);
                        }
                    }
                }
            );
    }

    @Override
    public void onDestroy() {
        back.cancel();
        backHandler.removeCallbacks(clearBackInFlight);
        super.onDestroy();
    }

    private void leaveApp(OnBackPressedCallback callback) {
        if (isFinishing()) return;
        // Disabled so a second back during teardown cannot pop a screen
        // that is already going away. Only the inbox or scan screen calls this.
        callback.setEnabled(false);
        finish();
    }
}
