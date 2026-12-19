// Command webhook-receiver stores every webhook delivery byte for byte and
// acknowledges it. It verifies nothing; the saved files feed signature tests.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const maxBody = 1 << 20

var tokenRE = regexp.MustCompile(`^[0-9a-f]{32,}$`)

// lockedWriter makes whole-line log writes safe from concurrent handlers.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func newHandler(token, dir string, now func() time.Time, out io.Writer) http.Handler {
	log := &lockedWriter{w: out}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.URL.Path, "/hook/")
		if r.Method != http.MethodPost || !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fmt.Fprintln(log, "rejected: body over 1 MB")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		base := now().UTC().Format("20060102T150405.000000000Z") + "-" + randHex()
		if err == nil {
			err = save(dir, base, body, r.Header)
		}
		if err != nil {
			fmt.Fprintf(log, "save failed: %v\n", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		sig := "missing"
		if r.Header.Get("Payonify-Signature") != "" {
			sig = "present"
		}
		fmt.Fprintf(log, "saved %s (%d bytes, signature header: %s)\n", base, len(body), sig)
		_, _ = io.WriteString(w, "ok")
	})
}

func randHex() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// save writes the body first, then the headers; the .headers file marks a complete pair.
func save(dir, base string, body []byte, h http.Header) error {
	var hdr strings.Builder
	hdr.WriteString("POST /hook/[token]\n")
	if err := h.Write(&hdr); err != nil {
		return err
	}
	if err := writeAtomic(dir, base+".body", body); err != nil {
		return err
	}
	if err := writeAtomic(dir, base+".headers", []byte(hdr.String())); err != nil {
		_ = os.Remove(filepath.Join(dir, base+".body"))
		return err
	}
	return nil
}

func writeAtomic(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".tmp-*") // CreateTemp makes the file mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func run(ctx context.Context, getenv func(string) string, log io.Writer) error {
	token := getenv("RECEIVER_PATH_TOKEN")
	if !tokenRE.MatchString(token) {
		return errors.New("RECEIVER_PATH_TOKEN must be at least 32 lowercase hex characters; make one with: openssl rand -hex 16")
	}
	dir, addr := getenv("WEBHOOK_DIR"), getenv("RECEIVER_ADDR")
	if dir == "" {
		dir = "webhooks"
	}
	if addr == "" {
		addr = ":8787"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           newHandler(token, dir, time.Now, log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	fmt.Fprintf(log, "listening on %s, saving to %s\n", ln.Addr(), dir)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		stop()
		os.Exit(1)
	}
}
