package cat.riftmate.app;

import android.Manifest;
import android.app.Activity;
import android.app.NotificationManager;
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
        web.setWebViewClient(new WebViewClient());
        web.setWebChromeClient(new WebChromeClient());
        web.setBackgroundColor(0xFF0C1311);
        web.addJavascriptInterface(new Bridge(), "RM");
        setContentView(web);
        handle(getIntent());
        web.loadUrl("file:///android_asset/index.html");
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
        ListenService.start(this);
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
        if (web != null && web.canGoBack()) web.goBack();
        else super.onBackPressed();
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
