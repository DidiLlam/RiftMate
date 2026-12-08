package cat.riftmate.app;

import android.content.Context;
import android.util.Base64;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.HashMap;
import java.util.Map;

/**
 * Your best plays, kept on the phone: the computer sends each one (a light version) over MQTT in pieces, here they
 * are written to the app's files and put together. Once a video is here it plays with the computer off. Pieces that
 * don't arrive are asked for again (the public broker sometimes drops one).
 */
final class VidStore {
    private static final class Job {
        int n;
        boolean[] have = new boolean[0];
        int got, asks;
        long last = System.currentTimeMillis(), start = System.currentTimeMillis();
    }

    private static final Map<String, Job> jobs = new HashMap<>();
    private static Context app;
    private static Thread watch;

    static String safe(String key) { return key.replaceAll("[^A-Za-z0-9_-]", "_"); }
    private static File dir() { File d = new File(app.getFilesDir(), "plays"); d.mkdirs(); return d; }
    static File file(Context c, String key) { app = c.getApplicationContext(); return new File(dir(), safe(key) + ".mp4"); }

    /** the plays already on the phone, of the ones given (a JSON list of keys) */
    static String have(Context c, String keysJson) {
        JSONArray out = new JSONArray();
        try {
            JSONArray ks = new JSONArray(keysJson);
            for (int i = 0; i < ks.length(); i++) if (file(c, ks.getString(i)).length() > 0) out.put(ks.getString(i));
        } catch (Exception ignored) { }
        return out.toString();
    }

    /** ask the computer for a play, unless it's here or on its way */
    static synchronized void want(Context c, String key) {
        app = c.getApplicationContext();
        if (file(c, key).length() > 0 || jobs.containsKey(key)) return;
        jobs.put(key, new Job());
        ensureWatch();
        new Thread(() -> ask(key, "")).start();
    }

    private static void ask(String key, String miss) {
        try {
            JSONObject o = new JSONObject().put("a", "get").put("w", "playvid").put("q", key).put("id", "store");
            if (!miss.isEmpty()) o.put("miss", miss);
            Link.send(o.toString());
        } catch (Exception ignored) { }
    }

    /** a message {"t":"vid","k":key,"i","n","c"} or {"t":"vid","k","error"} from the computer */
    static void chunk(Context c, JSONObject o) {
        app = c.getApplicationContext();
        String key = o.optString("k");
        if (key.isEmpty()) return;
        if (o.has("error")) {
            synchronized (VidStore.class) { jobs.remove(key); }
            page(key, "{\"k\":" + JSONObject.quote(key) + ",\"error\":" + JSONObject.quote(o.optString("error")) + "}");
            return;
        }
        int i = o.optInt("i"), n = o.optInt("n");
        if (n <= 0 || i < 0 || i >= n) return;
        Job j;
        synchronized (VidStore.class) {
            if (file(c, key).length() > 0) return;
            j = jobs.get(key);
            if (j == null) { j = new Job(); jobs.put(key, j); ensureWatch(); } // sent by itself (a new play)
            if (j.n != n) { j.n = n; j.have = new boolean[n]; j.got = 0; }
            j.last = System.currentTimeMillis();
            if (j.have[i]) return;
        }
        File parts = new File(dir(), "." + safe(key));
        parts.mkdirs();
        try (OutputStream out = new FileOutputStream(new File(parts, String.valueOf(i)))) {
            out.write(Base64.decode(o.optString("c"), Base64.DEFAULT));
        } catch (Exception e) {
            return;
        }
        boolean done;
        synchronized (VidStore.class) {
            j.have[i] = true;
            j.got++;
            done = j.got == j.n;
        }
        if (!done) {
            page(key, "{\"k\":" + JSONObject.quote(key) + ",\"got\":" + j.got + ",\"n\":" + j.n + "}");
            return;
        }
        File tmp = new File(dir(), safe(key) + ".tmp");
        try (OutputStream out = new FileOutputStream(tmp)) {
            byte[] buf = new byte[65536];
            for (int k = 0; k < n; k++) {
                File p = new File(parts, String.valueOf(k));
                try (InputStream in = new FileInputStream(p)) { for (int r; (r = in.read(buf)) > 0; ) out.write(buf, 0, r); }
                p.delete();
            }
        } catch (Exception e) {
            synchronized (VidStore.class) { jobs.remove(key); }
            return;
        }
        parts.delete();
        tmp.renameTo(file(c, key));
        synchronized (VidStore.class) { jobs.remove(key); }
        page(key, "{\"k\":" + JSONObject.quote(key) + ",\"done\":true,\"src\":" + JSONObject.quote("file://" + file(c, key).getAbsolutePath()) + "}");
    }

    private static void page(String key, String json) {
        Link.Page p = Link.page;
        if (p != null) p.got("{\"t\":\"vidst\",\"s\":" + json + "}");
    }

    private static synchronized void ensureWatch() {
        if (watch != null && watch.isAlive()) return;
        watch = new Thread(() -> {
            while (true) {
                try { Thread.sleep(3000); } catch (InterruptedException e) { return; }
                Map<String, String> again = new HashMap<>();
                synchronized (VidStore.class) {
                    if (jobs.isEmpty()) { watch = null; return; }
                    long now = System.currentTimeMillis();
                    for (Map.Entry<String, Job> e : new HashMap<>(jobs).entrySet()) {
                        Job j = e.getValue();
                        if (j.n == 0) { // nothing yet: the computer may be making the light version
                            if (now - j.start > 120000) { jobs.remove(e.getKey()); page(e.getKey(), "{\"k\":" + JSONObject.quote(e.getKey()) + ",\"error\":\"El vídeo no ha arribat.\"}"); }
                            continue;
                        }
                        if (now - j.last < 6000) continue;
                        if (j.asks >= 8) { jobs.remove(e.getKey()); page(e.getKey(), "{\"k\":" + JSONObject.quote(e.getKey()) + ",\"error\":\"El vídeo s'ha quedat a mitges.\"}"); continue; }
                        StringBuilder miss = new StringBuilder();
                        for (int i = 0, c = 0; i < j.n && c < 40; i++) if (!j.have[i]) { if (miss.length() > 0) miss.append(','); miss.append(i); c++; }
                        j.asks++;
                        j.last = now;
                        again.put(e.getKey(), miss.toString());
                    }
                }
                for (Map.Entry<String, String> e : again.entrySet()) ask(e.getKey(), e.getValue());
            }
        }, "rm-vids");
        watch.setDaemon(true);
        watch.start();
    }
}
