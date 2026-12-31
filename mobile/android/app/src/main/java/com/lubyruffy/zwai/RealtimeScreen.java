package com.lubyruffy.zwai;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.graphics.Bitmap;
import android.graphics.PixelFormat;
import android.graphics.Point;
import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.media.Image;
import android.media.ImageReader;
import android.media.projection.MediaProjection;
import android.media.projection.MediaProjectionManager;
import android.os.Build;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Looper;
import android.os.SystemClock;
import android.util.Base64;
import android.view.Display;
import java.io.ByteArrayOutputStream;

/** One projection and virtual display per system grant. Resize replaces the
 * surface only. Keep at most the latest bounded JPEG and no audio/files. */
final class RealtimeScreen {
    private final Context context;
    private final Runnable stopped;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final HandlerThread frames = new HandlerThread("call-share");
    private MediaProjection projection;
    private VirtualDisplay display;
    private volatile ImageReader reader;
    private volatile String latest;
    private int width, height;
    private long next;
    private final MediaProjection.Callback callback = new MediaProjection.Callback() {
        @Override public void onStop() { if (projection != null) stopped.run(); }
        @Override public void onCapturedContentResize(int w, int h) { resize(w, h); }
    };
    private final DisplayManager.DisplayListener orientation = new DisplayManager.DisplayListener() {
        public void onDisplayAdded(int id) {}
        public void onDisplayRemoved(int id) {}
        public void onDisplayChanged(int id) {
            if (id == Display.DEFAULT_DISPLAY) {
                Point size = displaySize();
                resize(size.x, size.y);
            }
        }
    };

    RealtimeScreen(Context ctx, Runnable ended) { context = ctx; stopped = ended; }

    private Point displaySize() {
        Point size = new Point();
        context.getSystemService(DisplayManager.class).getDisplay(Display.DEFAULT_DISPLAY).getRealSize(size);
        return size;
    }

    private int density() { return context.getResources().getDisplayMetrics().densityDpi; }

    void open(Intent grant) {
        frames.start();
        projection = context.getSystemService(MediaProjectionManager.class).getMediaProjection(Activity.RESULT_OK, grant);
        if (projection == null) throw new IllegalStateException();
        projection.registerCallback(callback, main);
        Point size = displaySize();
        resize(size.x, size.y);
        display = projection.createVirtualDisplay("zwai live", width, height, density(),
            DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR, reader.getSurface(), null, main);
        if (display == null) throw new IllegalStateException();
        if (Build.VERSION.SDK_INT < 34) context.getSystemService(DisplayManager.class).registerDisplayListener(orientation, main);
    }

    private void resize(int w, int h) {
        if (projection == null || w < 1 || h < 1) return;
        double scale = Math.min(1, 1024.0 / Math.max(w, h));
        int x = Math.max(2, (int) Math.round(w * scale)), y = Math.max(2, (int) Math.round(h * scale));
        if (x == width && y == height) return;
        width = x; height = y;
        ImageReader previous = reader;
        try {
            reader = ImageReader.newInstance(x, y, PixelFormat.RGBA_8888, 2);
            latest = null;
            reader.setOnImageAvailableListener(this::acquire, new Handler(frames.getLooper()));
            if (display != null) {
                display.resize(x, y, density());
                display.setSurface(reader.getSurface());
            }
        } catch (RuntimeException error) {
            if (display == null) throw error;
            stopped.run();
        } finally { if (previous != null) release(previous); }
    }

    private void release(ImageReader old) {
        old.setOnImageAvailableListener(null, null);
        new Handler(frames.getLooper()).post(old::close);
    }

    @SuppressLint("WrongConstant")
    private void acquire(ImageReader source) {
        if (reader != source) return;
        try (Image image = source.acquireLatestImage()) {
            long now = SystemClock.elapsedRealtime();
            if (image == null || now < next) return;
            next = now + 950;
            Image.Plane plane = image.getPlanes()[0];
            if (plane.getPixelStride() != 4) throw new IllegalStateException();
            int stride = plane.getRowStride() / 4;
            Bitmap padded = Bitmap.createBitmap(stride, image.getHeight(), Bitmap.Config.ARGB_8888);
            try {
                padded.copyPixelsFromBuffer(plane.getBuffer());
                Bitmap frame = Bitmap.createBitmap(padded, 0, 0, image.getWidth(), image.getHeight());
                try {
                    ByteArrayOutputStream data = new ByteArrayOutputStream();
                    if (frame.compress(Bitmap.CompressFormat.JPEG, 76, data) && data.size() < 1024 * 1024 && reader == source) {
                        latest = "data:image/jpeg;base64," + Base64.encodeToString(data.toByteArray(), Base64.NO_WRAP);
                    }
                } finally { if (frame != padded) frame.recycle(); }
            } finally { padded.recycle(); }
        } catch (RuntimeException error) {
            main.post(() -> { if (reader == source) stopped.run(); });
        }
    }

    String frame() { return latest; }

    void close() {
        if (Build.VERSION.SDK_INT < 34) context.getSystemService(DisplayManager.class).unregisterDisplayListener(orientation);
        if (display != null) display.release();
        if (reader != null) {
            ImageReader old = reader;
            reader = null;
            release(old);
        }
        if (projection != null) {
            projection.unregisterCallback(callback);
            projection.stop();
            projection = null;
        }
        latest = null;
        frames.quitSafely();
    }
}
