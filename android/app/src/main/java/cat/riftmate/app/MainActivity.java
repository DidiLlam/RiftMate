package cat.riftmate.app;

import android.Manifest;
import android.app.Activity;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.pm.PackageInstaller;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.PowerManager;
import android.os.VibrationEffect;
import android.os.Vibrator;
import android.provider.Settings;
import android.webkit.JavascriptInterface;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;

/** The app's screen: a web page in the app (assets/index.html) that talks to RiftMate on the computer. */
public class MainActivity extends Activity {
    private WebView web;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        ListenService.channels(this);
        web = new WebView(this);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setAllowFileAccess(true); // the plays kept in the app's files
        web.setWebViewClient(new WebViewClient());
        web.setWebChromeClient(new WebChromeClient() { // a video's full-screen button: the video over everything, lying down
            @Override
            public void onShowCustomView(android.view.View view, CustomViewCallback cb) { enterFull(view, cb); }
            @Override
            public void onHideCustomView() { exitFull(); }
        });
        web.setBackgroundColor(0xFF0C1311);
        web.addJavascriptInterface(new Bridge(), "RM");
        root = new android.widget.FrameLayout(this);
        root.addView(web, new android.widget.FrameLayout.LayoutParams(-1, -1));
        setContentView(root);
        handle(getIntent());
        showPage();
        // a newer page (the screens) without installing anything: shown as soon as it's here
        new Thread(() -> { if (WebUpd.check(this, appCode())) runOnUiThread(this::showPage); }).start();
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
        ListenService.start(this);
        Link.page = plain -> js("window.rmRelay&&rmRelay(" + org.json.JSONObject.quote(plain) + ")");
        Link.ensure(this);
    }

    @Override
    protected void onDestroy() {
        Link.page = null;
        super.onDestroy();
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        setIntent(i);
        handle(i);
        if (web != null) web.evaluateJavascript("window.rmWake&&rmWake()", null);
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (System.currentTimeMillis() - webChecked > 10 * 60000) { // back to the app: a newer page?
            webChecked = System.currentTimeMillis();
            new Thread(() -> { if (WebUpd.check(this, appCode())) runOnUiThread(this::showPage); }).start();
        }
        if (web != null) web.evaluateJavascript("window.rmWake&&rmWake()", null);
    }

    /** riftmate://pair?t=<topic> (the QR code on the computer), or the "Acceptar" button of the notification */
    private void handle(Intent i) {
        if (i == null) return;
        Uri u = i.getData();
        if (u != null && "riftmate".equals(u.getScheme())) {
            String t = u.getQueryParameter("t");
            if (t != null && t.matches("[A-Za-z0-9_-]{8,64}")) {
                Relay.prefs(this).edit().putString("topic", t).putBoolean("on", true).apply();
                ListenService.start(this);
            }
        }
        String ans = i.getStringExtra("answer");
        if (ans != null) {
            i.removeExtra("answer");
            getSystemService(NotificationManager.class).cancel(ListenService.ID_READY);
            Relay.send(this, ans);
        }
    }

    @Override
    public void onBackPressed() {
        if (fullView != null) { exitFull(); return; }
        if (web != null && web.canGoBack()) web.goBack();
        else super.onBackPressed();
    }

    private long webChecked = System.currentTimeMillis();
    private android.widget.FrameLayout root;
    private android.view.View fullView;
    private WebChromeClient.CustomViewCallback fullCb;

    private void enterFull(android.view.View v, WebChromeClient.CustomViewCallback cb) {
        if (fullView != null) { cb.onCustomViewHidden(); return; }
        fullView = v;
        fullCb = cb;
        v.setBackgroundColor(0xFF000000);
        root.addView(v, new android.widget.FrameLayout.LayoutParams(-1, -1));
        setRequestedOrientation(android.content.pm.ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
        immersive(true);
    }

    private void exitFull() {
        if (fullView == null) return;
        root.removeView(fullView);
        fullView = null;
        if (fullCb != null) fullCb.onCustomViewHidden();
        fullCb = null;
        setRequestedOrientation(android.content.pm.ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
        immersive(false);
    }

    @SuppressWarnings("deprecation")
    private void immersive(boolean on) {
        getWindow().getDecorView().setSystemUiVisibility(on
                ? android.view.View.SYSTEM_UI_FLAG_FULLSCREEN | android.view.View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | android.view.View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | android.view.View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                : 0);
    }

    private int appCode() {
        try {
            return (int) getPackageManager().getPackageInfo(getPackageName(), 0).getLongVersionCode();
        } catch (Exception e) {
            return 0;
        }
    }

    /** the page: the downloaded one if it's newer, else the one inside the app (its pictures are the app's either way) */
    private void showPage() {
        String html = WebUpd.page(this);
        if (html != null) web.loadDataWithBaseURL("file:///android_asset/index.html", html, "text/html", "utf-8", null);
        else web.loadUrl("file:///android_asset/index.html");
    }

    private void showVideo(String id) {
        final android.app.Dialog d = new android.app.Dialog(this, android.R.style.Theme_Black_NoTitleBar_Fullscreen);
        final android.widget.FrameLayout box = new android.widget.FrameLayout(this);
        final WebView v = new WebView(this);
        WebSettings ws = v.getSettings();
        ws.setJavaScriptEnabled(true);
        ws.setDomStorageEnabled(true);
        ws.setMediaPlaybackRequiresUserGesture(false);
        v.setBackgroundColor(0xFF000000);
        v.setWebViewClient(new WebViewClient());
        v.setWebChromeClient(new WebChromeClient() {
            private android.view.View full;
            @Override
            public void onShowCustomView(android.view.View view, CustomViewCallback cb) { // the player's full-screen button
                full = view;
                box.addView(view, new android.widget.FrameLayout.LayoutParams(-1, -1));
                setRequestedOrientation(android.content.pm.ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
            }
            @Override
            public void onHideCustomView() {
                if (full != null) box.removeView(full);
                full = null;
                setRequestedOrientation(android.content.pm.ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
            }
        });
        box.addView(v, new android.widget.FrameLayout.LayoutParams(-1, -1));
        d.setContentView(box);
        d.setOnDismissListener(x -> { v.loadUrl("about:blank"); v.destroy(); setRequestedOrientation(android.content.pm.ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED); });
        // YouTube's player needs to know which site it's on (without it: "error 153")
        java.util.Map<String, String> h = new java.util.HashMap<>();
        h.put("Referer", "https://riftmate.app/");
        v.loadUrl("https://www.youtube.com/embed/" + id + "?autoplay=1&playsinline=1&rel=0&origin=https://riftmate.app", h);
        d.show();
    }

    private void js(String code) {
        runOnUiThread(() -> { if (web != null) web.evaluateJavascript(code, null); });
    }

    class Bridge {
        @JavascriptInterface
        public String topic() { return Relay.topic(MainActivity.this); }

        @JavascriptInterface
        public void setTopic(String t) {
            if (t == null || !t.trim().matches("[A-Za-z0-9_-]{8,64}")) return;
            Relay.prefs(MainActivity.this).edit().putString("topic", t.trim()).putBoolean("on", true).apply();
            ListenService.start(MainActivity.this);
        }

        /** to the computer over MQTT; false when the link is down (the page uses ntfy then) */
        @JavascriptInterface
        public boolean relaySend(String plain) { return plain != null && Link.send(plain); }

        @JavascriptInterface
        public boolean relayUp() { return Link.up(); }

        @JavascriptInterface
        public boolean listening() { return Relay.on(MainActivity.this); }

        @JavascriptInterface
        public void setListening(boolean on) {
            Relay.prefs(MainActivity.this).edit().putBoolean("on", on).apply();
            if (on) ListenService.start(MainActivity.this); else ListenService.stop(MainActivity.this);
        }

        @JavascriptInterface
        public void vibrate() {
            Vibrator v = getSystemService(Vibrator.class);
            if (v != null) v.vibrate(VibrationEffect.createOneShot(40, VibrationEffect.DEFAULT_AMPLITUDE));
        }

        @JavascriptInterface
        public int version() {
            try { return getPackageManager().getPackageInfo(getPackageName(), 0).versionCode; } catch (Exception e) { return 0; }
        }

        /** the new version, in one tap: downloaded by the app and handed to Android, which asks you to confirm */
        @JavascriptInterface
        public void update(String url) {
            if (url == null || !url.startsWith("https://")) return;
            if (!getPackageManager().canRequestPackageInstalls()) { // the first time: allow RiftMate to install its updates
                runOnUiThread(() -> startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + getPackageName()))));
                js("rmUpd('perm')");
                return;
            }
            js("rmUpd('down')");
            new Thread(() -> {
                try {
                    PackageInstaller pi = getPackageManager().getPackageInstaller();
                    PackageInstaller.SessionParams sp = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
                    // Android 12+: once RiftMate installed itself, its next updates need no confirmation screen
                    if (Build.VERSION.SDK_INT >= 31) sp.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED);
                    int sid = pi.createSession(sp);
                    try (PackageInstaller.Session s = pi.openSession(sid)) {
                        HttpURLConnection h = (HttpURLConnection) new URL(url).openConnection();
                        h.setConnectTimeout(15000);
                        h.setReadTimeout(30000);
                        try (InputStream in = h.getInputStream(); OutputStream out = s.openWrite("riftmate.apk", 0, -1)) {
                            byte[] buf = new byte[65536];
                            for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
                            s.fsync(out);
                        }
                        Intent i = new Intent(MainActivity.this, UpdateReceiver.class);
                        PendingIntent p = PendingIntent.getBroadcast(MainActivity.this, 3, i, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_MUTABLE);
                        s.commit(p.getIntentSender());
                    }
                    js("rmUpd('ready')");
                } catch (Exception e) {
                    js("rmUpd('error')");
                }
            }).start();
        }

        /** a GET for the page, without the browser's cross-site rules (Riot's sites, the relay's files); the answer
         *  comes back as rmFetched(id, ok, text) */
        @JavascriptInterface
        public void fetch(final String url, final String id) {
            if (url == null || !url.startsWith("https://")) return;
            new Thread(() -> {
                String text = null;
                HttpURLConnection h = null;
                try {
                    h = (HttpURLConnection) new URL(url).openConnection();
                    h.setConnectTimeout(15000);
                    h.setReadTimeout(30000);
                    h.setRequestProperty("User-Agent", "RiftMate-Android");
                    if (h.getResponseCode() == 200) {
                        try (InputStream in = h.getInputStream()) {
                            java.io.ByteArrayOutputStream bo = new java.io.ByteArrayOutputStream();
                            byte[] buf = new byte[65536];
                            for (int n; (n = in.read(buf)) > 0; ) bo.write(buf, 0, n);
                            text = bo.toString("UTF-8");
                        }
                    }
                } catch (Exception ignored) {
                } finally {
                    if (h != null) h.disconnect();
                }
                js("rmFetched(" + org.json.JSONObject.quote(id) + "," + (text != null) + "," + org.json.JSONObject.quote(text == null ? "" : text) + ")");
            }).start();
        }

        /** a YouTube video, played inside the app (a full-screen player; back closes it) */
        @JavascriptInterface
        public void playVideo(final String id) {
            if (id == null || !id.matches("[A-Za-z0-9_-]{11}")) return;
            runOnUiThread(() -> showVideo(id));
        }

        /** your plays kept on the phone: which of these keys are here; ask for one; where one is */
        @JavascriptInterface
        public String vidHave(String keysJson) { return VidStore.have(MainActivity.this, keysJson); }

        /** deletes the plays kept on the phone (they're watched from Drive now) */
        @JavascriptInterface
        public void vidClear() {
            java.io.File d = new java.io.File(getFilesDir(), "plays");
            java.io.File[] fs = d.listFiles();
            if (fs != null) for (java.io.File f : fs) {
                java.io.File[] in = f.listFiles();
                if (in != null) for (java.io.File x : in) x.delete();
                f.delete();
            }
        }

        @JavascriptInterface
        public void vidWant(String key) { if (key != null && !key.isEmpty()) VidStore.want(MainActivity.this, key); }

        @JavascriptInterface
        public String vidSrc(String key) {
            java.io.File f = VidStore.file(MainActivity.this, key);
            return f.length() > 0 ? "file://" + f.getAbsolutePath() : "";
        }

        @JavascriptInterface
        public void open(String url) {
            if (url != null && url.startsWith("https://")) startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)));
        }

        /** so Android doesn't put the listening to sleep (the notification would come late or never) */
        @JavascriptInterface
        public boolean batteryOk() {
            PowerManager pm = getSystemService(PowerManager.class);
            return pm != null && pm.isIgnoringBatteryOptimizations(getPackageName());
        }

        @JavascriptInterface
        public void askBattery() {
            runOnUiThread(() -> {
                try {
                    startActivity(new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + getPackageName())));
                } catch (Exception e) {
                    startActivity(new Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS));
                }
            });
        }
    }
}
