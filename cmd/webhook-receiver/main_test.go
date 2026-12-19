package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const tok = "0123456789abcdef0123456789abcdef"

var fixed = time.Date(2026, 12, 19, 15, 30, 12, 123456789, time.UTC)

func newTest(t *testing.T) (http.Handler, string, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	var log bytes.Buffer
	return newHandler(tok, dir, func() time.Time { return fixed }, &log), dir, &log
}

func post(h http.Handler, path string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestConfigErrors(t *testing.T) {
	canary := "CANARYVALUE"
	for name, v := range map[string]string{
		"missing":   "",
		"short":     strings.Repeat("a", 31),
		"uppercase": strings.Repeat("A", 32),
		"nonhex":    strings.Repeat("g", 32),
		"canary":    canary + strings.Repeat("z", 32),
	} {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"RECEIVER_PATH_TOKEN": v, "WEBHOOK_DIR": filepath.Join(t.TempDir(), "w"), "RECEIVER_ADDR": "127.0.0.1:0"}
			err := run(context.Background(), func(k string) string { return env[k] }, io.Discard)
			if err == nil {
				t.Fatal("want error")
			}
			want := "RECEIVER_PATH_TOKEN must be at least 32 lowercase hex characters; make one with: openssl rand -hex 16"
			if err.Error() != want {
				t.Fatalf("got %q", err)
			}
			if v != "" && strings.Contains(err.Error(), v) {
				t.Fatal("error leaks value")
			}
		})
	}
}

func TestRunCreatesDirAndStops(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "w")
	env := map[string]string{"RECEIVER_PATH_TOKEN": tok, "WEBHOOK_DIR": dir, "RECEIVER_ADDR": "127.0.0.1:0"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var log bytes.Buffer
	if err := run(ctx, func(k string) string { return env[k] }, &log); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	if !strings.HasPrefix(log.String(), "listening on 127.0.0.1:") || !strings.Contains(log.String(), ", saving to "+dir) {
		t.Fatalf("log %q", log.String())
	}
	if strings.Contains(log.String(), tok) {
		t.Fatal("token logged")
	}
}

func TestRunDefaultsAndBadAddr(t *testing.T) {
	t.Chdir(t.TempDir())
	env := map[string]string{"RECEIVER_PATH_TOKEN": tok, "RECEIVER_ADDR": "256.0.0.1:bad"}
	if err := run(context.Background(), func(k string) string { return env[k] }, io.Discard); err == nil {
		t.Fatal("want listen error")
	}
	if _, err := os.Stat("webhooks"); err != nil {
		t.Fatal("default dir not created")
	}
}

func TestRunBadDir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, nil, 0o600)
	env := map[string]string{"RECEIVER_PATH_TOKEN": tok, "WEBHOOK_DIR": filepath.Join(f, "sub")}
	if err := run(context.Background(), func(k string) string { return env[k] }, io.Discard); err == nil {
		t.Fatal("want mkdir error")
	}
}

func TestRouting404(t *testing.T) {
	h, dir, log := newTest(t)
	cases := []struct{ method, path string }{
		{"GET", "/hook/" + tok},
		{"PUT", "/hook/" + tok},
		{"POST", "/hook/"},
		{"POST", "/hook"},
		{"POST", "/hook/" + tok + "/x"},
		{"POST", "/hook/" + strings.Repeat("0", 32)},
		{"POST", "/hook/" + tok[:31]},
		{"POST", "/"},
		{"POST", "/other/" + tok},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader("x"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 404 || w.Body.Len() != 0 {
			t.Errorf("%s %s: %d %q", c.method, c.path, w.Code, w.Body.String())
		}
	}
	if n := len(files(t, dir)); n != 0 {
		t.Fatalf("%d files", n)
	}
	if log.Len() != 0 {
		t.Fatalf("logged %q", log.String())
	}
}

func TestSave(t *testing.T) {
	h, dir, log := newTest(t)
	body := []byte("\xff\xfe\r\n  trailing  \r\n{ \"a\" :1 ,\n\t\"b\":  [ ] }  ")
	w := post(h, "/hook/"+tok, body, map[string]string{"Payonify-Signature": "t=1,v1=ab"})
	if w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	names := files(t, dir)
	if len(names) != 2 {
		t.Fatalf("files %v", names)
	}
	var bodyName, hdrName string
	for _, n := range names {
		switch filepath.Ext(n) {
		case ".body":
			bodyName = n
		case ".headers":
			hdrName = n
		}
	}
	if bodyName == "" || hdrName == "" {
		t.Fatalf("files %v", names)
	}
	prefix := "20261219T153012.123456789Z-"
	if !strings.HasPrefix(bodyName, prefix) || len(bodyName) != len(prefix)+8+len(".body") {
		t.Fatalf("name %q", bodyName)
	}
	got, _ := os.ReadFile(filepath.Join(dir, bodyName))
	if !bytes.Equal(got, body) {
		t.Fatal("body differs")
	}
	hd, _ := os.ReadFile(filepath.Join(dir, hdrName))
	if !strings.HasPrefix(string(hd), "POST /hook/[token]\n") || !strings.Contains(string(hd), "Payonify-Signature: t=1,v1=ab") {
		t.Fatalf("headers %q", hd)
	}
	if strings.Contains(string(hd), tok) {
		t.Fatal("token in headers")
	}
	for _, n := range names {
		st, _ := os.Stat(filepath.Join(dir, n))
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", n, st.Mode().Perm())
		}
	}
	want := fmt.Sprintf("saved %s (%d bytes, signature header: present)\n", strings.TrimSuffix(bodyName, ".body"), len(body))
	if log.String() != want {
		t.Fatalf("log %q want %q", log.String(), want)
	}
}

func TestSignatureMissing(t *testing.T) {
	h, _, log := newTest(t)
	post(h, "/hook/"+tok, []byte("abc"), nil)
	if !strings.HasSuffix(log.String(), "(3 bytes, signature header: missing)\n") {
		t.Fatalf("log %q", log.String())
	}
}

func TestBodyCap(t *testing.T) {
	h, dir, log := newTest(t)
	if w := post(h, "/hook/"+tok, make([]byte, 1<<20), nil); w.Code != 200 {
		t.Fatalf("1MB: %d", w.Code)
	}
	if len(files(t, dir)) != 2 {
		t.Fatal("1MB not saved")
	}
	h2, dir2, log2 := newTest(t)
	w := post(h2, "/hook/"+tok, make([]byte, 1<<20+1), nil)
	if w.Code != 413 {
		t.Fatalf("got %d", w.Code)
	}
	if len(files(t, dir2)) != 0 {
		t.Fatal("files saved")
	}
	if log2.String() != "rejected: body over 1 MB\n" {
		t.Fatalf("log %q", log2.String())
	}
	_ = log
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestReadError(t *testing.T) {
	h, dir, log := newTest(t)
	r := httptest.NewRequest("POST", "/hook/"+tok, errReader{})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 500 || len(files(t, dir)) != 0 || !strings.HasPrefix(log.String(), "save failed: ") {
		t.Fatalf("%d %v %q", w.Code, files(t, dir), log.String())
	}
}

func TestWriteFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	h, dir, log := newTest(t)
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	w := post(h, "/hook/"+tok, []byte("x"), nil)
	if w.Code != 500 {
		t.Fatalf("got %d", w.Code)
	}
	if !strings.HasPrefix(log.String(), "save failed: ") {
		t.Fatalf("log %q", log.String())
	}
	if n := files(t, dir); len(n) != 0 {
		t.Fatalf("stray %v", n)
	}
}

func TestLogHygiene(t *testing.T) {
	h, _, log := newTest(t)
	post(h, "/hook/"+tok, []byte("BODYCANARY"), map[string]string{"X-Test": "HEADERCANARY", "Payonify-Signature": "SIGCANARY"})
	post(h, "/hook/"+strings.Repeat("1", 32), []byte("BODYCANARY"), nil)
	post(h, "/hook/"+tok, make([]byte, 1<<20+1), map[string]string{"X-Test": "HEADERCANARY"})
	for _, c := range []string{"BODYCANARY", "HEADERCANARY", "SIGCANARY", tok} {
		if strings.Contains(log.String(), c) {
			t.Fatalf("log leaks %s: %q", c, log.String())
		}
	}
}

func TestConcurrent(t *testing.T) {
	h, dir, _ := newTest(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w := post(h, "/hook/"+tok, []byte(fmt.Sprint(i)), nil); w.Code != 200 {
				t.Errorf("code %d", w.Code)
			}
		}()
	}
	wg.Wait()
	names := files(t, dir)
	if len(names) != 40 {
		t.Fatalf("%d files", len(names))
	}
	seen := map[string]bool{}
	for _, n := range names {
		seen[strings.TrimSuffix(strings.TrimSuffix(n, ".body"), ".headers")] = true
	}
	if len(seen) != 20 {
		t.Fatalf("%d distinct", len(seen))
	}
	for b := range seen {
		for _, ext := range []string{".body", ".headers"} {
			if _, err := os.Stat(filepath.Join(dir, b+ext)); err != nil {
				t.Fatal(err)
			}
		}
	}
}
