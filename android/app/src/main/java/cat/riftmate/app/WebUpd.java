package cat.riftmate.app;

import android.content.Context;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

/**
 * The app's screens (the page and its script) update by themselves, without installing anything: the newest page is
 * published next to the APK (web.html, web.json) and kept in the app's files. Only a change in the app's own Java
 * code still needs a new APK; web.json says which app version a page needs, so an older app keeps its own page.
 */
final class WebUpd {
    static final String JSON = "https://raw.githubusercontent.com/DidiLlam/RiftMate/dist/web.json";

    static int bundled(Context c) {
        try (InputStream in = c.getAssets().open("webv.txt")) {
            return Integer.parseInt(new String(read(in), StandardCharsets.UTF_8).trim());
        } catch (Exception e) {
            return 0;
        }
    }

    private static File file(Context c) { return new File(c.getFilesDir(), "web.html"); }
    private static File ver(Context c) { return new File(c.getFilesDir(), "web.v"); }

    static int saved(Context c) {
        try (InputStream in = new java.io.FileInputStream(ver(c))) {
            return Integer.parseInt(new String(read(in), StandardCharsets.UTF_8).trim());
        } catch (Exception e) {
            return 0;
        }
    }

    /** the downloaded page, if it's newer than the one inside the APK */
    static String page(Context c) {
        if (saved(c) <= bundled(c) || !file(c).exists()) return null;
        try (InputStream in = new java.io.FileInputStream(file(c))) {
            return new String(read(in), StandardCharsets.UTF_8);
        } catch (Exception e) {
            return null;
        }
    }

    /** looks for a newer page; true if one was downloaded (the caller shows it) */
    static boolean check(Context c, int appCode) {
        try {
            JSONObject j = new JSONObject(new String(get(JSON + "?t=" + System.currentTimeMillis()), StandardCharsets.UTF_8));
            int v = j.optInt("v"), need = j.optInt("app");
            int have = Math.max(bundled(c), saved(c));
            if (v <= have || need > appCode) return false;
            byte[] html = get(j.getString("url") + "?v=" + v);
            if (html.length < 1000) return false;
            try (FileOutputStream o = new FileOutputStream(file(c))) { o.write(html); }
            try (FileOutputStream o = new FileOutputStream(ver(c))) { o.write(String.valueOf(v).getBytes(StandardCharsets.UTF_8)); }
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    private static byte[] get(String u) throws Exception {
        HttpURLConnection h = (HttpURLConnection) new URL(u).openConnection();
        h.setConnectTimeout(10000);
        h.setReadTimeout(20000);
        h.setUseCaches(false);
        try (InputStream in = h.getInputStream()) {
            return read(in);
        } finally {
            h.disconnect();
        }
    }

    private static byte[] read(InputStream in) throws java.io.IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        byte[] buf = new byte[65536];
        for (int n; (n = in.read(buf)) > 0; ) b.write(buf, 0, n);
        return b.toByteArray();
    }
}
