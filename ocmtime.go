package ocdav

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	"golang.org/x/net/webdav"
)

// This file is what this module has that the one it is derived from does not.
//
// rclone and the ownCloud/Nextcloud clients send the file's modification time
// along with a PUT, in an X-OC-Mtime header. A plain WebDAV
// server ignores it, so every uploaded file carries the time of the upload
// rather than the time of the source, and the next sync cannot tell what
// changed. Honouring the header makes the stored file keep the source's time.

// withOCMtime wraps fs so that a request carrying X-OC-Mtime stores its files
// with the time it asks for. Without the header the wrapper does nothing and
// the file system behaves exactly as before.
func withOCMtime(fs webdav.FileSystem, w http.ResponseWriter, r *http.Request) webdav.FileSystem {
	mtime := parseOCMtime(r)
	if mtime.IsZero() {
		return fs
	}
	return ocFS{FileSystem: fs, mtime: mtime, w: w}
}

// parseOCMtime reads the requested modification time, a unix timestamp in
// seconds. A missing, unparsable or non-positive value means the request said
// nothing and the file keeps the time the write gives it.
func parseOCMtime(r *http.Request) time.Time {
	sec, err := strconv.ParseInt(r.Header.Get("X-OC-Mtime"), 10, 64)
	if err != nil || sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

type ocFS struct {
	webdav.FileSystem
	mtime time.Time
	w     http.ResponseWriter
}

// OpenFile hands back a file that reports and stores the requested time. Only
// writes are wrapped: reading a file is not the client saying anything about
// when it was written. A COPY comes through here too, so it is covered.
func (fs ocFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	f, err := fs.FileSystem.OpenFile(ctx, name, flag, perm)
	if err != nil || flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return f, err
	}
	fs.accepted()
	return ocFile{File: f, mtime: fs.mtime}, nil
}

// Rename carries the requested time over a MOVE, which is how a chunked upload
// puts the assembled file in its place. The rename itself has already
// succeeded by then: a file stored with the wrong time is still a stored file,
// so a failure to set it is not turned into a failed move.
func (fs ocFS) Rename(ctx context.Context, oldName, newName string) error {
	if err := fs.FileSystem.Rename(ctx, oldName, newName); err != nil {
		return err
	}
	f, err := fs.FileSystem.OpenFile(ctx, newName, os.O_RDONLY, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	if path := diskPath(f); path != "" {
		_ = os.Chtimes(path, fs.mtime, fs.mtime)
		fs.accepted()
	}
	return nil
}

// accepted tells the client the time was taken, the way ownCloud does. The
// header is set through the map because Set would canonicalise the name to
// X-Oc-Mtime, and clients match on the spelling they sent.
func (fs ocFS) accepted() {
	if fs.w != nil {
		fs.w.Header()["X-OC-MTime"] = []string{"accepted"}
	}
}

type ocFile struct {
	webdav.File
	mtime time.Time
}

// Stat reports the requested time rather than the one the write just left on
// disk. x/net/webdav stats the file before closing it and builds the ETag from
// what it gets, so this is what keeps the ETag of a PUT equal to the one a
// later PROPFIND reports - otherwise every upload would look changed.
func (f ocFile) Stat() (os.FileInfo, error) {
	fi, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return ocFileInfo{FileInfo: fi, mtime: f.mtime}, nil
}

// Close sets the time once the writing is over, so nothing that follows the
// last write moves it back.
func (f ocFile) Close() error {
	err := f.File.Close()
	if err != nil {
		return err
	}
	if path := diskPath(f.File); path != "" {
		_ = os.Chtimes(path, f.mtime, f.mtime)
	}
	return nil
}

type ocFileInfo struct {
	os.FileInfo
	mtime time.Time
}

func (fi ocFileInfo) ModTime() time.Time { return fi.mtime }

// diskPath is where the file system put the file. webdav.Dir joins the name
// onto its root and gives the result to os.OpenFile, and an *os.File remembers
// the path it was opened with - so the file says where it lives and this fork
// does not have to reimplement Dir's unexported path resolution. A file system
// whose files do not know their path is left alone.
func diskPath(f webdav.File) string {
	if n, ok := f.(interface{ Name() string }); ok {
		return n.Name()
	}
	return ""
}

// Interface guards
var (
	_ webdav.FileSystem = ocFS{}
	_ webdav.File       = ocFile{}
)
