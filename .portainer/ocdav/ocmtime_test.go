package ocdav

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"go.uber.org/zap"
	"golang.org/x/net/webdav"
)

// request runs one request through the handler the module builds, which is the
// point: the test has to see the file system the fork wires in, not one the
// test wired in itself.
func request(t *testing.T, root, method, path string, body string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	wd := WebDAV{Root: root}
	wd.lockSystem = webdav.NewMemLS()
	wd.logger = zap.NewNop()

	r := httptest.NewRequest(method, path, strings.NewReader(body))
	// Set, not the map: a header a client sent reaches a handler in the
	// canonical spelling, whatever it was typed as on the wire.
	for name, value := range header {
		r.Header.Set(name, value)
	}
	r = r.WithContext(context.WithValue(r.Context(), caddy.ReplacerCtxKey, caddy.NewReplacer()))

	w := httptest.NewRecorder()
	if err := wd.ServeHTTP(w, r, nil); err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return w
}

func TestPutHonoursOCMtime(t *testing.T) {
	root := t.TempDir()
	want := time.Unix(1000000000, 0)

	w := request(t, root, http.MethodPut, "/a.txt", "hello", map[string]string{
		"X-OC-Mtime": fmt.Sprint(want.Unix()),
	})

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusCreated)
	}
	fi, err := os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(want) {
		t.Errorf("mtime = %v, want %v", fi.ModTime(), want)
	}
	// the ETag x/net/webdav builds is modtime and size, so a client that
	// compares the one it got from the PUT with the one a PROPFIND reports
	// would see the file as changed if the PUT answered with the upload time.
	if got, want := w.Header().Get("ETag"), fmt.Sprintf(`"%x%x"`, want.UnixNano(), fi.Size()); got != want {
		t.Errorf("ETag = %s, want %s", got, want)
	}
	if got := w.Result().Header["X-OC-MTime"]; len(got) != 1 || got[0] != "accepted" {
		t.Errorf("X-OC-MTime = %v, want [accepted]", got)
	}
}

func TestPutWithoutOCMtimeKeepsWriteTime(t *testing.T) {
	root := t.TempDir()

	before := time.Now().Add(-time.Second)
	w := request(t, root, http.MethodPut, "/a.txt", "hello", map[string]string{})
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusCreated)
	}

	fi, err := os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.ModTime().Before(before) {
		t.Errorf("mtime = %v, want the time of the write", fi.ModTime())
	}
	if got, ok := w.Result().Header["X-OC-MTime"]; ok {
		t.Errorf("X-OC-MTime = %v, want nothing: the request did not ask", got)
	}
}

func TestBadOCMtimeIsIgnored(t *testing.T) {
	root := t.TempDir()

	for _, value := range []string{"", "yesterday", "-1", "0", "1e9"} {
		before := time.Now().Add(-time.Second)
		w := request(t, root, http.MethodPut, "/a.txt", "hello", map[string]string{
			"X-OC-Mtime": value,
		})
		if w.Code != http.StatusCreated {
			t.Fatalf("%q: status = %d, want %d", value, w.Code, http.StatusCreated)
		}
		fi, err := os.Stat(filepath.Join(root, "a.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if fi.ModTime().Before(before) {
			t.Errorf("%q: mtime = %v, want the time of the write", value, fi.ModTime())
		}
	}
}

// a chunked upload assembles the file under a temporary name and MOVEs it into
// place, so the time has to survive the move as well.
func TestMoveHonoursOCMtime(t *testing.T) {
	root := t.TempDir()
	want := time.Unix(1000000000, 0)

	request(t, root, http.MethodPut, "/tmp.txt", "hello", map[string]string{})
	w := request(t, root, "MOVE", "/tmp.txt", "", map[string]string{
		"Destination": "/a.txt",
		"X-OC-Mtime":  fmt.Sprint(want.Unix()),
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusCreated)
	}

	fi, err := os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(want) {
		t.Errorf("mtime = %v, want %v", fi.ModTime(), want)
	}
}

// a GET carries no claim about when anything was written, and a file system
// that is not asked for a time is the one upstream builds.
func TestGetIsUntouched(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := time.Unix(1000000000, 0)
	if err := os.Chtimes(filepath.Join(root, "a.txt"), want, want); err != nil {
		t.Fatal(err)
	}

	w := request(t, root, http.MethodGet, "/a.txt", "", map[string]string{
		"X-OC-Mtime": fmt.Sprint(time.Now().Unix()),
	})
	if got := w.Body.String(); got != "hello" {
		t.Errorf("body = %q, want %q", got, "hello")
	}
	fi, err := os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(want) {
		t.Errorf("mtime = %v, want %v: a read changes nothing", fi.ModTime(), want)
	}
}
