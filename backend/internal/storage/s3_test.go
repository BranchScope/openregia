package storage

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openregia/internal/model"
)

// bucket is an S3 as small as it can be, which breaks when a test asks it to.
type bucket struct {
	mu    sync.Mutex
	files map[string][]byte
	fail  func(*http.Request) bool // this one goes wrong
	stall chan struct{}            // downloads stop halfway until it closes
	deaf  chan struct{}            // uploads are not read until it closes
}

func (b *bucket) names() (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.files {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (b *bucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b.fail != nil && b.fail(r) {
		http.Error(w, "", http.StatusForbidden) // the client does not try this one again
		return
	}
	if b.deaf != nil && r.Method == http.MethodPut {
		<-b.deaf
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/music/")
	type object struct {
		Key          string
		Size         int
		LastModified string
	}
	switch {
	case r.URL.Query().Has("list-type"):
		var l struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []object
		}
		for k, v := range b.files {
			if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
				l.Contents = append(l.Contents, object{k, len(v), "2026-01-01T00:00:00.000Z"})
			}
		}
		_ = xml.NewEncoder(w).Encode(l)
	case r.Method == http.MethodPut && r.Header.Get("X-Amz-Copy-Source") != "":
		from, _ := url.PathUnescape(r.Header.Get("X-Amz-Copy-Source"))
		b.files[key] = b.files[strings.TrimPrefix(strings.TrimPrefix(from, "/"), "music/")]
		_, _ = io.WriteString(w, `<CopyObjectResult><ETag>"x"</ETag><LastModified>2026-01-02T00:00:00.000Z</LastModified></CopyObjectResult>`)
	case r.Method == http.MethodDelete:
		delete(b.files, key)
		w.WriteHeader(http.StatusNoContent)
	case b.files[key] == nil:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.Header().Set("ETag", `"x"`)
		var file io.ReadSeeker = bytes.NewReader(b.files[key])
		if b.stall != nil && r.Method == http.MethodGet {
			file = &halfway{file, len(b.files[key]) / 2, b.stall}
		}
		http.ServeContent(w, r, "", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), file)
	}
}

// halfway gives the first half and then nothing, without closing.
type halfway struct {
	io.ReadSeeker
	left int
	wait chan struct{}
}

func (h *halfway) Read(p []byte) (int, error) {
	if h.left == 0 {
		<-h.wait
		return 0, io.ErrUnexpectedEOF
	}
	n, err := h.ReadSeeker.Read(p[:min(len(p), h.left)])
	h.left -= n
	return n, err
}

func openBucket(t *testing.T, b *bucket) Driver {
	srv := httptest.NewServer(b)
	t.Cleanup(srv.Close)
	d, err := newS3(&model.StorageLocation{S3Endpoint: srv.URL, S3Region: "us-east-1", S3Bucket: "music", S3AccessKey: "k", S3SecretKey: "s", S3PathStyle: true}, &cache{dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A folder moves whole or not at all: with half of it in the new place, the library would lose the other tracks.
func TestS3RenameAllOrNothing(t *testing.T) {
	old := []string{"a/1", "a/2", "a/3", "b"}
	for name, x := range map[string]struct {
		fail func(*http.Request) bool
		want []string
		ok   bool
	}{
		"all well":     {nil, []string{"b", "z/1", "z/2", "z/3"}, true},
		"a copy fails": {func(r *http.Request) bool { return r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/2") }, old, false},
		"a deletion fails": {func(r *http.Request) bool {
			return r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "a/2")
		}, []string{"a/2", "b", "z/1", "z/2", "z/3"}, true},
	} {
		b := &bucket{files: map[string][]byte{}, fail: x.fail}
		for _, k := range old {
			b.files[k] = []byte(k)
		}
		if err := openBucket(t, b).Rename("a", "z"); (err == nil) != x.ok || !slices.Equal(b.names(), x.want) {
			t.Errorf("%s: %v, %v", name, err, b.names())
		}
	}
}

// A download that stops halfway does not hold the radio forever.
func TestStalledDownload(t *testing.T) {
	b := &bucket{files: map[string][]byte{"song.mp3": bytes.Repeat([]byte("x"), 1<<20)}, stall: make(chan struct{})}
	d := openBucket(t, b)
	defer close(b.stall)
	defer func(was time.Duration) { patience = was }(patience)
	patience = 300 * time.Millisecond
	done := make(chan error, 1)
	go func() { _, err := d.Local("song.mp3"); done <- err }()
	select {
	case err := <-done:
		if err == nil || !Down(d) {
			t.Errorf("half a file passed for a whole one: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Error("it is still waiting")
	}
	if l, _ := os.ReadDir(d.(*s3driver).cache.dir); len(l) > 0 {
		t.Errorf("something was left in the cache: %v", l)
	}
}

// An upload that stops halfway with the connection still open ends, instead of holding whoever waits for it forever.
func TestStalledUpload(t *testing.T) {
	b := &bucket{files: map[string][]byte{}, deaf: make(chan struct{})}
	d := openBucket(t, b)
	defer close(b.deaf)
	defer func(was time.Duration) { patienceUp = was }(patienceUp)
	patienceUp = 500 * time.Millisecond
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, bytes.Repeat([]byte("x"), 15<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- d.Put("song.mp3", f) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("it says that it has arrived")
		}
	case <-time.After(8 * time.Second):
		t.Error("it is still waiting")
	}
}

// A storage that does not answer a question has not said that the name is free.
func TestTakenOrUnknown(t *testing.T) {
	b := &bucket{files: map[string][]byte{"a": []byte("a"), "b": []byte("b")}}
	d := openBucket(t, b)
	if there, err := Exists(d, "a"); !there || err != nil {
		t.Error("a:", there, err)
	}
	if there, err := Exists(d, "c"); there || err != nil {
		t.Error("c:", there, err)
	}
	b.fail = func(r *http.Request) bool { return r.Method == http.MethodHead && strings.HasSuffix(r.URL.Path, "/b") }
	if there, err := Exists(d, "b"); there || err == nil {
		t.Error("b:", there, err)
	}
	if err := d.Rename("a", "b"); err == nil || string(b.files["b"]) != "b" {
		t.Errorf("a file took the place of another: %v, %s", err, b.files["b"])
	}
}
