package phone

import "testing"

func FuzzSDP(f *testing.F) {
	f.Add([]byte("v=0\r\no=- 1 1 IN IP4 192.0.2.1\r\ns=-\r\nc=IN IP4 192.0.2.1\r\nt=0 0\r\nm=audio 4000 RTP/AVP 9 8 0 101\r\na=rtpmap:101 telephone-event/8000\r\na=ptime:20\r\n"))
	f.Add([]byte("v=0\r\nc=IN IP6 ::1\r\nm=audio 99999 RTP/AVP 300\r\n"))
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = readSDP(b); clean(string(b), 40) })
}
