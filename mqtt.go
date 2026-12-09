package main

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The link with the phone app over MQTT (EMQX's free public broker): no daily message limit, unlike ntfy.sh's
// free tier (250 a day), and faster. The broker is public, so everything goes end-to-end encrypted (AES-256-GCM)
// with a key made from the pairing topic, which only the PC and the phone know; the MQTT topic is a hash of it.
// ntfy.sh stays as the fallback: if the broker can't be reached, everything goes the old way.
//
// A minimal MQTT 3.1.1 client (connect, subscribe, publish QoS 0/1, ping): the app needs nothing more.

// the broker's addresses, in order: TLS first; plain TCP if TLS can't be set up (a network that blocks the port,
// a certificate the system doesn't know). The messages are encrypted end to end either way.
func mqttAddrs() []string {
	if a := os.Getenv("LT_MQTT_ADDR"); a != "" { // tests: "tcp://127.0.0.1:18830"
		return []string{a}
	}
	return []string{"tls://broker.emqx.io:8883", "tcp://broker.emqx.io:1883"}
}

// mqttBase: the MQTT topic of a pairing ("rm1/<hash>"), and the key of its messages
func mqttBase(topic string) string {
	h := sha256.Sum256([]byte("riftmate-mqtt|" + topic))
	return "rm1/" + hex.EncodeToString(h[:16])
}
func mqttKey(topic string) []byte {
	h := sha256.Sum256([]byte("riftmate-key|" + topic))
	return h[:]
}

func mqttSeal(topic string, plain []byte) []byte {
	blk, _ := aes.NewCipher(mqttKey(topic))
	g, _ := cipher.NewGCM(blk)
	nonce := make([]byte, 12)
	rand.Read(nonce)
	return g.Seal(nonce, nonce, plain, nil)
}
func mqttOpen(topic string, sealed []byte) ([]byte, error) {
	if len(sealed) < 12+16 {
		return nil, errors.New("short")
	}
	blk, _ := aes.NewCipher(mqttKey(topic))
	g, _ := cipher.NewGCM(blk)
	return g.Open(nil, sealed[:12], sealed[12:], nil)
}

type mqttClient struct {
	conn net.Conn
	r    *bufio.Reader
	wmu  sync.Mutex
	pid  uint16
}

func mqttString(s string) []byte {
	b := make([]byte, 2+len(s))
	binary.BigEndian.PutUint16(b, uint16(len(s)))
	copy(b[2:], s)
	return b
}
func mqttPacket(head byte, body []byte) []byte {
	out := []byte{head}
	n := len(body)
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		out = append(out, d)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

func mqttDial(addr, clientID string) (*mqttClient, error) {
	var conn net.Conn
	var err error
	d := &net.Dialer{Timeout: 10 * time.Second}
	switch {
	case strings.HasPrefix(addr, "tls://"):
		host := strings.TrimPrefix(addr, "tls://")
		conn, err = tls.DialWithDialer(d, "tcp", host, &tls.Config{ServerName: strings.Split(host, ":")[0]})
	case strings.HasPrefix(addr, "tcp://"):
		conn, err = d.Dial("tcp", strings.TrimPrefix(addr, "tcp://"))
	default:
		return nil, fmt.Errorf("adreça MQTT estranya: %s", addr)
	}
	if err != nil {
		return nil, err
	}
	c := &mqttClient{conn: conn, r: bufio.NewReader(conn)}
	body := append(mqttString("MQTT"), 4, 0x02, 0, 60) // level 4 (3.1.1), clean session, keepalive 60 s
	body = append(body, mqttString(clientID)...)
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write(mqttPacket(0x10, body)); err != nil {
		conn.Close()
		return nil, err
	}
	h, p, err := c.read()
	if err != nil || h>>4 != 2 || len(p) < 2 || p[1] != 0 {
		conn.Close()
		if err == nil {
			err = fmt.Errorf("el servidor no ha acceptat la connexió (%v)", p)
		}
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return c, nil
}

func (c *mqttClient) read() (byte, []byte, error) {
	h, err := c.r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, mul := 0, 1
	for i := 0; i < 4; i++ {
		b, err := c.r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n += int(b&0x7f) * mul
		mul *= 128
		if b&0x80 == 0 {
			break
		}
	}
	if n > 4<<20 {
		return 0, nil, errors.New("paquet massa gran")
	}
	p := make([]byte, n)
	_, err = io.ReadFull(c.r, p)
	return h, p, err
}

func (c *mqttClient) write(b []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	_, err := c.conn.Write(b)
	return err
}
func (c *mqttClient) nextID() uint16 {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.pid++
	if c.pid == 0 {
		c.pid = 1
	}
	return c.pid
}
func (c *mqttClient) subscribe(topic string) error {
	id := c.nextID()
	body := []byte{byte(id >> 8), byte(id)}
	body = append(body, mqttString(topic)...)
	body = append(body, 1) // QoS 1
	return c.write(mqttPacket(0x82, body))
}
func (c *mqttClient) publish(topic string, payload []byte) error {
	id := c.nextID()
	body := append(mqttString(topic), byte(id>>8), byte(id))
	body = append(body, payload...)
	return c.write(mqttPacket(0x32, body)) // QoS 1: the broker confirms (the PUBACK is read by the loop)
}
func (c *mqttClient) close() { c.conn.Close() }

// ---- the link: one connection, kept up while "accept from the phone" is on ----

var (
	mqttMu    sync.Mutex
	mqttCur   *mqttClient
	mqttTopic string
	mqttUp    atomic.Bool
	// the channel the phone last used ("mqtt" or "ntfy"): the answers go back the same way
	qpLastVia atomic.Value
)

func phoneVia() string {
	v, _ := qpLastVia.Load().(string)
	return v
}

// mqttSend: an encrypted message to the phone on "<base>/<sub>" ("s": state and answers, "n": notifications)
func mqttSend(topic, sub string, plain []byte) error {
	mqttMu.Lock()
	c, t := mqttCur, mqttTopic
	mqttMu.Unlock()
	if c == nil || t != topic {
		return errors.New("sense connexió MQTT")
	}
	return c.publish(mqttBase(topic)+"/"+sub, mqttSeal(topic, plain))
}

func mqttLoop() {
	wait := 5 * time.Second
	logged := ""
	for {
		cfg := qpLoad()
		if !cfg.On {
			time.Sleep(3 * time.Second)
			continue
		}
		id := make([]byte, 6)
		rand.Read(id)
		var c *mqttClient
		var err error
		addr := ""
		for _, a := range mqttAddrs() {
			if c, err = mqttDial(a, "rm-pc-"+hex.EncodeToString(id)); err == nil {
				addr = a
				break
			}
		}
		if err == nil {
			err = c.subscribe(mqttBase(cfg.Topic) + "/r")
		}
		if err != nil {
			if logged != err.Error() {
				logged = err.Error()
				logf("MQTT: no puc connectar amb el servidor (%v); el mòbil va per ntfy mentrestant", err)
			}
			if c != nil {
				c.close()
			}
			time.Sleep(wait)
			if wait < 2*time.Minute {
				wait *= 2
			}
			continue
		}
		wait, logged = 5*time.Second, ""
		mqttMu.Lock()
		mqttCur, mqttTopic = c, cfg.Topic
		mqttMu.Unlock()
		mqttUp.Store(true)
		logf("MQTT: connectat (%s), esperant el mòbil", addr)
		done := make(chan struct{})
		go func() { // keepalive, and a new connection when the pairing changes or the option goes off
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					if q := qpLoad(); !q.On || q.Topic != cfg.Topic || c.write([]byte{0xC0, 0}) != nil {
						c.close()
						return
					}
				}
			}
		}()
		for {
			c.conn.SetReadDeadline(time.Now().Add(100 * time.Second))
			h, p, err := c.read()
			if err != nil {
				break
			}
			if h>>4 != 3 || len(p) < 2 { // only PUBLISH matters here (CONNACK/SUBACK/PUBACK/PINGRESP are fine)
				continue
			}
			tl := int(binary.BigEndian.Uint16(p))
			if len(p) < 2+tl {
				continue
			}
			rest := p[2+tl:]
			if qos := (h >> 1) & 3; qos > 0 && len(rest) >= 2 {
				c.write([]byte{0x40, 2, rest[0], rest[1]})
				rest = rest[2:]
			}
			msg, err := mqttOpen(cfg.Topic, rest)
			if err != nil {
				continue // not ours, or tampered with
			}
			qpLastVia.Store("mqtt")
			qpHandle(cfg.Topic, strings.TrimSpace(string(msg))) // in order: a hover, then the lock
		}
		close(done)
		c.close()
		mqttMu.Lock()
		if mqttCur == c {
			mqttCur = nil
		}
		mqttMu.Unlock()
		mqttUp.Store(false)
		logf("MQTT: connexió tancada; reconnecto")
		time.Sleep(3 * time.Second)
	}
}

// phoneOut: a message for the app ("state", answers): the way the phone last came (MQTT when it's up), else ntfy
// Over MQTT whenever it's up (the phone listens there as soon as its link connects, even if this question came by
// ntfy because the app had just opened); by ntfy too only if the phone last came that way.
func phoneOut(topic string, plain []byte) error {
	viaMQTT := mqttUp.Load() && mqttSend(topic, "s", plain) == nil
	if viaMQTT && phoneVia() != "ntfy" { // by ntfy too only if the phone came that way last
		return nil
	}
	if err := qpPost(topic+"-s", plain); err != nil && !viaMQTT {
		return err
	}
	return nil
}
