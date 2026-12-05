package cat.riftmate.app;

import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.EOFException;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.Arrays;

import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;
import javax.net.ssl.SSLSocketFactory;

/**
 * A minimal MQTT 3.1.1 client (connect, subscribe, publish QoS 1, ping) and the end-to-end encryption of RiftMate's
 * messages: the broker is public (EMQX's free one), so everything is AES-256-GCM with a key made from the pairing
 * topic, which only the PC and the phone know. Plain Java (no Android): the same code is tested on the computer.
 */
final class Mqtt {
    /** the broker, in order: TLS; plain TCP if TLS fails (the messages are encrypted end to end either way) */
    static String[] addrs = {"tls://broker.emqx.io:8883", "tcp://broker.emqx.io:1883"};

    /** "rm1/<hash>": the MQTT topic of a pairing (the same as the PC's mqttBase) */
    static String base(String topic) {
        return "rm1/" + hex(sha("riftmate-mqtt|" + topic), 16);
    }

    static byte[] key(String topic) {
        return sha("riftmate-key|" + topic);
    }

    static byte[] seal(String topic, byte[] plain) throws Exception {
        byte[] nonce = new byte[12];
        new SecureRandom().nextBytes(nonce);
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.ENCRYPT_MODE, new SecretKeySpec(key(topic), "AES"), new GCMParameterSpec(128, nonce));
        byte[] ct = c.doFinal(plain);
        byte[] out = new byte[12 + ct.length];
        System.arraycopy(nonce, 0, out, 0, 12);
        System.arraycopy(ct, 0, out, 12, ct.length);
        return out;
    }

    static byte[] open(String topic, byte[] sealed) throws Exception {
        if (sealed.length < 28) throw new IOException("short");
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.DECRYPT_MODE, new SecretKeySpec(key(topic), "AES"), new GCMParameterSpec(128, sealed, 0, 12));
        return c.doFinal(sealed, 12, sealed.length - 12);
    }

    private static byte[] sha(String s) {
        try {
            return MessageDigest.getInstance("SHA-256").digest(s.getBytes(StandardCharsets.UTF_8));
        } catch (Exception e) {
            throw new RuntimeException(e);
        }
    }

    private static String hex(byte[] b, int n) {
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < n; i++) sb.append(String.format("%02x", b[i]));
        return sb.toString();
    }

    interface Handler {
        void message(String topic, byte[] payload);
    }

    private final Socket sock;
    private final InputStream in;
    private final OutputStream out;
    private int pid = 0;

    /** the first address that answers */
    static Mqtt connect(String clientId, int keepAlive) throws IOException {
        IOException last = null;
        for (String a : addrs) {
            try {
                return new Mqtt(a, clientId, keepAlive);
            } catch (IOException e) {
                last = e;
            }
        }
        throw last != null ? last : new IOException("no address");
    }

    private Mqtt(String addr, String clientId, int keepAlive) throws IOException {
        Socket s;
        if (addr.startsWith("tls://")) {
            String[] hp = addr.substring(6).split(":");
            Socket raw = new Socket();
            raw.connect(new InetSocketAddress(hp[0], Integer.parseInt(hp[1])), 10000);
            javax.net.ssl.SSLSocket ss = (javax.net.ssl.SSLSocket) ((SSLSocketFactory) SSLSocketFactory.getDefault()).createSocket(raw, hp[0], Integer.parseInt(hp[1]), true);
            ss.setSoTimeout(10000);
            ss.startHandshake(); // checks the certificate (and the host name, below)
            if (!javax.net.ssl.HttpsURLConnection.getDefaultHostnameVerifier().verify(hp[0], ss.getSession())) {
                ss.close();
                throw new IOException("certificate host");
            }
            s = ss;
        } else {
            String[] hp = addr.substring(6).split(":");
            s = new Socket();
            s.connect(new InetSocketAddress(hp[0], Integer.parseInt(hp[1])), 10000);
        }
        sock = s;
        in = new BufferedInputStream(s.getInputStream());
        out = s.getOutputStream();
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        str(b, "MQTT");
        b.write(4);          // 3.1.1
        b.write(0x02);       // clean session
        b.write(keepAlive >> 8);
        b.write(keepAlive & 0xff);
        str(b, clientId);
        sock.setSoTimeout(10000);
        write(0x10, b.toByteArray());
        int h = in.read();
        byte[] p = body();
        if (h >> 4 != 2 || p.length < 2 || p[1] != 0) throw new IOException("connack " + Arrays.toString(p));
    }

    private static void str(ByteArrayOutputStream b, String s) {
        byte[] x = s.getBytes(StandardCharsets.UTF_8);
        b.write(x.length >> 8);
        b.write(x.length & 0xff);
        b.write(x, 0, x.length);
    }

    private synchronized void write(int head, byte[] body) throws IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        b.write(head);
        int n = body.length;
        do {
            int d = n % 128;
            n /= 128;
            if (n > 0) d |= 0x80;
            b.write(d);
        } while (n > 0);
        b.write(body, 0, body.length);
        out.write(b.toByteArray());
        out.flush();
    }

    private byte[] body() throws IOException {
        int n = 0, mul = 1;
        for (int i = 0; i < 4; i++) {
            int d = in.read();
            if (d < 0) throw new EOFException();
            n += (d & 0x7f) * mul;
            mul *= 128;
            if ((d & 0x80) == 0) break;
        }
        if (n > (4 << 20)) throw new IOException("too big");
        byte[] p = new byte[n];
        for (int r = 0; r < n; ) {
            int k = in.read(p, r, n - r);
            if (k < 0) throw new EOFException();
            r += k;
        }
        return p;
    }

    private synchronized int nextId() {
        pid = pid % 65535 + 1;
        return pid;
    }

    void subscribe(String... topics) throws IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        int id = nextId();
        b.write(id >> 8);
        b.write(id & 0xff);
        for (String t : topics) {
            str(b, t);
            b.write(1);
        }
        write(0x82, b.toByteArray());
    }

    void publish(String topic, byte[] payload) throws IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        str(b, topic);
        int id = nextId();
        b.write(id >> 8);
        b.write(id & 0xff);
        b.write(payload, 0, payload.length);
        write(0x32, b.toByteArray());
    }

    void ping() throws IOException {
        write(0xC0, new byte[0]);
    }

    /** reads until the connection ends (an exception); a read timeout of readMs keeps it honest */
    void loop(Handler h, int readMs) throws IOException {
        sock.setSoTimeout(readMs);
        while (true) {
            int head = in.read();
            if (head < 0) throw new EOFException();
            byte[] p = body();
            if (head >> 4 != 3 || p.length < 2) continue;
            int tl = ((p[0] & 0xff) << 8) | (p[1] & 0xff);
            if (p.length < 2 + tl) continue;
            String topic = new String(p, 2, tl, StandardCharsets.UTF_8);
            int off = 2 + tl;
            if (((head >> 1) & 3) > 0 && p.length >= off + 2) {
                write(0x40, new byte[]{p[off], p[off + 1]});
                off += 2;
            }
            h.message(topic, Arrays.copyOfRange(p, off, p.length));
        }
    }

    void close() {
        try { sock.close(); } catch (IOException ignored) { }
    }
}
