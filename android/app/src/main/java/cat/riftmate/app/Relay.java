package cat.riftmate.app;

import android.content.Context;
import android.content.SharedPreferences;

import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

/** The relay (ntfy.sh) between the phone and RiftMate on the computer, and the app's settings. */
final class Relay {
    static final String BASE = "https://ntfy.sh";

    static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences("rm", Context.MODE_PRIVATE);
    }

    static String topic(Context c) {
        return prefs(c).getString("topic", "");
    }

    static boolean on(Context c) {
        return prefs(c).getBoolean("on", true) && !topic(c).isEmpty();
    }

    /** Sends a message to the computer: over MQTT when the link is up, else ntfy ("<topic>-r"); in the background. */
    static void send(final Context c, final String body) {
        final String t = topic(c);
        if (t.isEmpty()) return;
        new Thread(() -> { if (!Link.send(body)) post(BASE + "/" + t + "-r", body); }).start();
    }

    static boolean post(String url, String body) {
        HttpURLConnection h = null;
        try {
            h = (HttpURLConnection) new URL(url).openConnection();
            h.setConnectTimeout(10000);
            h.setReadTimeout(10000);
            h.setRequestMethod("POST");
            h.setDoOutput(true);
            try (OutputStream o = h.getOutputStream()) {
                o.write(body.getBytes(StandardCharsets.UTF_8));
            }
            return h.getResponseCode() == 200;
        } catch (Exception e) {
            return false;
        } finally {
            if (h != null) h.disconnect();
        }
    }
}
