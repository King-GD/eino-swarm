package com.lubyruffy.zwai;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.IBinder;

/** Lives only for an explicitly selected projection. The grant, socket and
 * media never enter a service intent or a restartable notification. */
public final class RealtimeShareService extends Service {
    private static final int NOTICE = 39012;
    private static final String CHANNEL = "live-screen";
    private static String owner;
    private static Runnable begin, stopped;
    private String active;

    static void start(Context ctx, String id, Runnable ready, Runnable stop) {
        if (owner != null) throw new IllegalStateException();
        owner = id;
        begin = ready;
        stopped = stop;
        Intent intent = new Intent(ctx, RealtimeShareService.class).putExtra("id", id);
        if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(intent);
        else ctx.startService(intent);
    }

    static void finish(Context ctx, String id) {
        if (!id.equals(owner)) return;
        owner = null;
        begin = stopped = null;
        ctx.stopService(new Intent(ctx, RealtimeShareService.class));
    }

    @Override public IBinder onBind(Intent intent) { return null; }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        String id = intent == null ? null : intent.getStringExtra("id");
        if (id == null || !id.equals(owner)) {
            if (owner == null) stopSelf(startId);
            return START_NOT_STICKY;
        }
        if ("end".equals(intent.getAction())) {
            if (stopped != null) stopped.run();
            return START_NOT_STICKY;
        }
        active = id;
        try {
            Notification.Builder builder;
            if (Build.VERSION.SDK_INT >= 26) {
                NotificationChannel channel = new NotificationChannel(CHANNEL, getString(R.string.share_channel), NotificationManager.IMPORTANCE_LOW);
                getSystemService(NotificationManager.class).createNotificationChannel(channel);
                builder = new Notification.Builder(this, CHANNEL);
            } else builder = new Notification.Builder(this);
            Intent end = new Intent(this, RealtimeShareService.class).putExtra("id", id).setAction("end");
            PendingIntent stop = PendingIntent.getService(this, id.hashCode(), end, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
            Intent front = new Intent(this, MainActivity.class);
            Notification notification = builder.setContentTitle(getString(R.string.sharing_screen))
                .setContentText(getString(R.string.sharing_detail))
                .setSmallIcon(android.R.drawable.ic_menu_share)
                .setOngoing(true)
                .setContentIntent(PendingIntent.getActivity(this, NOTICE, front, PendingIntent.FLAG_IMMUTABLE))
                .addAction(new Notification.Action.Builder(null, getString(R.string.end_call), stop).build())
                .build();
            if (Build.VERSION.SDK_INT >= 29) {
                int type = ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION;
                if (Build.VERSION.SDK_INT >= 30) type |= ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE;
                startForeground(NOTICE, notification, type);
            } else startForeground(NOTICE, notification);
            Runnable ready = begin;
            begin = null;
            if (ready != null) ready.run();
        } catch (RuntimeException error) {
            if (stopped != null) stopped.run();
            stopSelf(startId);
        }
        return START_NOT_STICKY;
    }

    @Override public void onDestroy() {
        if (active != null && active.equals(owner) && stopped != null) stopped.run();
        super.onDestroy();
    }
}
