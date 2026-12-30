package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"testing"
)

func raw(t *testing.T, s string) []byte {
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// open is what a browser does with a message.
func open(t *testing.T, msg []byte, mine *ecdh.PrivateKey, auth []byte) string {
	salt, pub, text := msg[:16], msg[21:86], msg[86:]
	theirs, err := ecdh.P256().NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := mine.ECDH(theirs)
	ikm, _ := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(mine.PublicKey().Bytes())+string(pub), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	blk, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(blk)
	out, err := gcm.Open(nil, nonce, text, nil)
	if err != nil || out[len(out)-1] != 2 {
		t.Fatal(err, out)
	}
	return string(out[:len(out)-1])
}

// The example of RFC 8291, appendix A.
func TestSealLikeTheStandard(t *testing.T) {
	mine, err := ecdh.P256().NewPrivateKey(raw(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := seal([]byte("When I grow up, I want to be a watermelon"), "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "BTBZMqHH6r4Tts7J_aSIgg", mine, raw(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Error(b64.EncodeToString(got))
	}
}

func TestSealAndOpen(t *testing.T) {
	theirs, _ := ecdh.P256().GenerateKey(rand.Reader)
	mine, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth, salt := make([]byte, 16), make([]byte, 16)
	_, _ = rand.Read(auth)
	_, _ = rand.Read(salt)
	const text = "È in onda «La notte» 🎙"
	msg, err := seal([]byte(text), b64.EncodeToString(theirs.PublicKey().Bytes())+"=", b64.EncodeToString(auth), mine, salt)
	if err != nil {
		t.Fatal(err)
	}
	if got := open(t, msg, theirs, auth); got != text {
		t.Error(got)
	}
	if _, err := seal([]byte(text), "nonsense", "x", mine, salt); err == nil {
		t.Error("wrong keys have to be refused")
	}
}

func TestPushAllowed(t *testing.T) {
	for u, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc": true, "https://updates.push.services.mozilla.com/wpush/v2/x": true, "https://web.push.apple.com/Qx": true, "https://db5p.notify.windows.com/w/?token=x": true,
		"http://fcm.googleapis.com/x": false, "https://fcm.googleapis.com.evil.test/x": false, "https://evil.test/?fcm.googleapis.com": false, "https://127.0.0.1/": false, "https://fcm.googleapis.com:8443/x": false,
		"https://a@fcm.googleapis.com/x": false, "": false, "https://xfcm.googleapis.com/": false,
	} {
		if PushAllowed(u) != want {
			t.Error(u)
		}
	}
}
