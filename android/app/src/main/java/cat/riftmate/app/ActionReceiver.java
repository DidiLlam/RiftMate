package cat.riftmate.app;

import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** The buttons of the "game found" notification: the answer goes to the computer, which clicks it in the client. */
public class ActionReceiver extends BroadcastReceiver {
    static PendingIntent pending(Context c, String what) {
        Intent i = new Intent(c, ActionReceiver.class).putExtra("what", what).setAction("cat.riftmate." + what);
        return PendingIntent.getBroadcast(c, what.hashCode(), i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    @Override
    public void onReceive(Context c, Intent intent) {
        final String what = intent.getStringExtra("what");
        final PendingResult pr = goAsync();
        c.getSystemService(NotificationManager.class).cancel(ListenService.ID_READY);
        final String t = Relay.topic(c);
        new Thread(() -> {
            Relay.post(Relay.BASE + "/" + t + "-r", what);
            pr.finish();
        }).start();
    }
}
