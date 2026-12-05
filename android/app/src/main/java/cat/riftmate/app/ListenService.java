package cat.riftmate.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.media.AudioAttributes;
import android.os.Build;
import android.os.IBinder;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

/**
 * Keeps listening to RiftMate on the computer (through the relay) while the phone is in your pocket: when a game is
 * found, a notification with "Acceptar" and "Rebutjar"; when it's your turn in champion select, one that opens the app.
 */
public class ListenService extends Service {
    static final int ID_SVC = 1, ID_READY = 2, ID_TURN = 3;
    private volatile boolean running;
    private Thread worker;

    static void start(Context c) {
        if (!Relay.on(c)) return;
        Intent i = new Intent(c, ListenService.class);
        if (Build.VERSION.SDK_INT >= 26) c.startForegroundService(i);
        else c.startService(i);
    }

    static void stop(Context c) {
        c.stopService(new Intent(c, ListenService.class));
    }

    static void channels(Context c) {
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        NotificationChannel svc = new NotificationChannel("svc", "RiftMate escoltant", NotificationManager.IMPORTANCE_MIN);
        svc.setShowBadge(false);
        nm.createNotificationChannel(svc);
        // the app's own sound (a short chime), not the phone's alarm. A channel's sound can't change once made:
        // the old channel ("ready", with the alarm) goes away and this one takes its place
        nm.deleteNotificationChannel("ready");
        NotificationChannel ready = new NotificationChannel("ready2", "Partida trobada", NotificationManager.IMPORTANCE_HIGH);
        ready.enableVibration(true);
        ready.setVibrationPattern(new long[]{0, 300, 150, 300});
        ready.setSound(android.net.Uri.parse("android.resource://" + c.getPackageName() + "/" + R.raw.found),
                new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION_EVENT)
                        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build());
        nm.createNotificationChannel(ready);
        nm.createNotificationChannel(new NotificationChannel("friends", "Amics", NotificationManager.IMPORTANCE_DEFAULT));
        NotificationChannel turn = new NotificationChannel("turn", "El teu torn", NotificationManager.IMPORTANCE_HIGH);
        turn.enableVibration(true);
        nm.createNotificationChannel(turn);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        channels(this);
        PendingIntent open = PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
        Notification n = new Notification.Builder(this, "svc")
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle("RiftMate")
                .setContentText("Esperant que salti la partida")
                .setContentIntent(open)
                .setOngoing(true)
                .build();
        if (Build.VERSION.SDK_INT >= 34) startForeground(ID_SVC, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING);
        else startForeground(ID_SVC, n);
        Link.ensure(this);
        if (!running) {
            running = true;
            worker = new Thread(this::loop);
            worker.start();
        }
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        running = false;
        if (worker != null) worker.interrupt();
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    private void loop() {
        String last = "";
        while (running) {
            String topic = Relay.topic(this);
            if (topic.isEmpty() || !Relay.on(this)) {
                stopSelf();
                return;
            }
            HttpURLConnection h = null;
            try {
                String since = last.isEmpty() ? "30s" : last;
                h = (HttpURLConnection) new URL(Relay.BASE + "/" + topic + "/json?since=" + since).openConnection();
                h.setConnectTimeout(15000);
                h.setReadTimeout(120000); // ntfy sends a keepalive every 45 s
                BufferedReader r = new BufferedReader(new InputStreamReader(h.getInputStream(), StandardCharsets.UTF_8));
                String line;
                while (running && (line = r.readLine()) != null) {
                    try {
                        JSONObject m = new JSONObject(line);
                        if (!"message".equals(m.optString("event"))) continue;
                        last = m.optString("id", last);
                        // older than a minute: a game long gone
                        if (System.currentTimeMillis() / 1000 - m.optLong("time") > 60) continue;
                        handle(m);
                    } catch (Exception ignored) {
                    }
                }
            } catch (Exception e) {
                try { Thread.sleep(5000); } catch (InterruptedException ie) { return; }
            } finally {
                if (h != null) h.disconnect();
            }
        }
    }

    private void handle(JSONObject m) {
        JSONArray tags = m.optJSONArray("tags");
        String kind = "";
        if (tags != null) for (int i = 0; i < tags.length(); i++) {
            String t = tags.optString(i);
            if (t.startsWith("rm-")) kind = t.substring(3);
        }
        show(this, kind, m.optString("title", ""), m.optString("message", ""));
    }

    // the same notification can come twice (over MQTT and over ntfy): shown once
    private static final java.util.Map<String, Long> seen = new java.util.HashMap<>();

    private static synchronized boolean fresh(String key, long windowMs) {
        long now = System.currentTimeMillis();
        Long at = seen.get(key);
        if (at != null && now - at < windowMs) return false;
        seen.put(key, now);
        if (seen.size() > 50) seen.clear();
        return true;
    }

    /** a notification from the computer: kind "ready" (a game found), "turn", "ok" (accepted), "friend" */
    static void show(Context c, String kind, String title, String message) {
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        PendingIntent open = PendingIntent.getActivity(c, 1, new Intent(c, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE);
        switch (kind) {
            case "ready": {
                if (!fresh("ready", 30000)) return;
                Notification n = new Notification.Builder(c, "ready2")
                        .setSmallIcon(R.drawable.ic_stat)
                        .setContentTitle("Partida trobada!")
                        .setContentText("Tens uns 10 segons per acceptar-la")
                        .setCategory(Notification.CATEGORY_EVENT)
                        .setContentIntent(open)
                        .setAutoCancel(true)
                        .setOnlyAlertOnce(true)
                        .setTimeoutAfter(20000)
                        .addAction(new Notification.Action.Builder(null, "Acceptar", PendingIntent.getActivity(c, 7,
                                new Intent(c, MainActivity.class).putExtra("answer", "accept").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT)).build())
                        .addAction(new Notification.Action.Builder(null, "Rebutjar", ActionReceiver.pending(c, "decline")).build())
                        .build();
                nm.notify(ID_READY, n);
                break;
            }
            case "turn": {
                if (!fresh("turn" + title, 20000)) return;
                nm.cancel(ID_READY);
                Notification n = new Notification.Builder(c, "turn")
                        .setSmallIcon(R.drawable.ic_stat)
                        .setContentTitle(title.isEmpty() ? "Et toca" : title)
                        .setContentText(message + " Toca per obrir.")
                        .setContentIntent(open)
                        .setAutoCancel(true)
                        .setOnlyAlertOnce(true)
                        .setTimeoutAfter(40000)
                        .build();
                nm.notify(ID_TURN, n);
                break;
            }
            case "ok":
                nm.cancel(ID_READY);
                break;
            case "friend": { // a friend finished a game
                if (!fresh("friend" + title + message, 600000)) return;
                Notification n = new Notification.Builder(c, "friends")
                        .setSmallIcon(R.drawable.ic_stat)
                        .setContentTitle(title.isEmpty() ? "RiftMate" : title)
                        .setContentText(message)
                        .setContentIntent(open)
                        .setAutoCancel(true)
                        .build();
                nm.notify(100 + (int) (System.currentTimeMillis() % 1000), n);
                break;
            }
        }
    }
}
