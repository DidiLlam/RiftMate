package cat.riftmate.app;

import android.content.Context;

import org.json.JSONObject;

import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;

/**
 * The live link with RiftMate on the computer over MQTT (one connection for the whole app): what the PC sends on
 * "<base>/s" goes to the page, notifications on "<base>/n" to the notification bar; what the phone sends goes on
 * "<base>/r". All encrypted (see Mqtt). When it's down, the app falls back to ntfy.sh.
 */
final class Link {
    interface Page {
        void got(String plain);
    }

    static volatile Page page;           // the app's screen, while it's open
    private static volatile Mqtt cur;
    private static volatile String curTopic = "";
    private static Thread th;
    private static Context app;

    static synchronized void ensure(Context c) {
        app = c.getApplicationContext();
        if (th != null && th.isAlive()) return;
        th = new Thread(Link::run, "rm-mqtt");
        th.setDaemon(true);
        th.start();
    }

    static boolean up() {
        return cur != null;
    }

    private static boolean wanted(String topic) {
        return !topic.isEmpty() && (Relay.on(app) || page != null);
    }

    private static void run() {
        long wait = 3000;
        while (true) {
            final String topic = Relay.topic(app);
            if (!wanted(topic)) {
                sleep(3000);
                continue;
            }
            Mqtt m = null;
            try {
                byte[] id = new byte[6];
                new SecureRandom().nextBytes(id);
                StringBuilder cid = new StringBuilder("rm-ph-");
                for (byte b : id) cid.append(String.format("%02x", b));
                m = Mqtt.connect(cid.toString(), 60);
                final String base = Mqtt.base(topic);
                m.subscribe(base + "/s", base + "/n");
                cur = m;
                curTopic = topic;
                wait = 3000;
                final Mqtt mm = m;
                Thread pinger = new Thread(() -> {
                    while (cur == mm) {
                        sleep(25000);
                        if (cur != mm) return;
                        if (!Relay.topic(app).equals(topic) || !wanted(topic)) { mm.close(); return; }
                        try { mm.ping(); } catch (Exception e) { mm.close(); return; }
                    }
                });
                pinger.setDaemon(true);
                pinger.start();
                Page p0 = page;
                if (p0 != null) p0.got("{\"t\":\"link\",\"up\":true}");
                m.loop((t, payload) -> {
                    String plain;
                    try {
                        plain = new String(Mqtt.open(topic, payload), StandardCharsets.UTF_8);
                    } catch (Exception e) {
                        return; // not ours
                    }
                    if (t.endsWith("/n")) {
                        try {
                            JSONObject o = new JSONObject(plain);
                            ListenService.show(app, o.optString("kind"), o.optString("title"), o.optString("message"));
                        } catch (Exception ignored) {
                        }
                    } else if (plain.startsWith("{\"t\":\"vid\"")) { // a piece of a play's video: kept here
                        try { VidStore.chunk(app, new JSONObject(plain)); } catch (Exception ignored) { }
                    } else {
                        Page p = page;
                        if (p != null) p.got(plain);
                    }
                }, 90000);
            } catch (Exception e) {
                // fall through: reconnect
            }
            if (m != null) m.close();
            cur = null;
            Page p = page;
            if (p != null) p.got("{\"t\":\"link\",\"up\":false}");
            sleep(wait);
            wait = Math.min(wait * 2, 60000);
        }
    }

    /** to the computer over MQTT; false if the link is down (the caller uses ntfy). Never on the main thread. */
    static boolean send(String plain) {
        Mqtt m = cur;
        if (m == null) return false;
        try {
            m.publish(Mqtt.base(curTopic) + "/r", Mqtt.seal(curTopic, plain.getBytes(StandardCharsets.UTF_8)));
            return true;
        } catch (Exception e) {
            m.close();
            return false;
        }
    }

    private static void sleep(long ms) {
        try { Thread.sleep(ms); } catch (InterruptedException ignored) { }
    }
}
