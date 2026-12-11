package xdocc

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

// rewriteFiles is a small site whose content links into the source tree.
func rewriteFiles(content string) map[string]string {
	return map[string]string{
		".templates/page.html":               `{{ data.Content }}`,
		".templates/list.html":               `{% for x in data.Items %}{{ x.Content }}{% endfor %}`,
		"1-events[Events]/1-a.md":            content,
		"1-events[Events]/2025-UZH-qotp.pdf": "pdf",
		"1-events[Events]/1-sub/1-bazo18.md": "bazo",
		"1-events[Events]/logo.svg":          "<svg/>",
		"2-about.md":                         "about",
	}
}

// page renders one markdown file and returns its page, with the paragraph
// markup goldmark puts around a single line taken off.
func (b *build) page(name string) string {
	s := strings.ReplaceAll(b.read(name), "\n", "")
	s = strings.TrimPrefix(s, "<p>")
	return strings.TrimSuffix(s, "</p>")
}

func TestRewriteSourceName(t *testing.T) {
	b := newBuild(t, rewriteFiles("[x](2025-UZH-qotp.pdf)"))
	b.compile()
	if got, want := b.page("events/a.html"), `<a href="UZH-qotp.pdf">x</a>`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if !b.exists("events/UZH-qotp.pdf") || b.exists("events/2025-UZH-qotp.pdf") {
		t.Error("the file is published once, under its clean name")
	}
}

func TestRewritePublishedNameUnchanged(t *testing.T) {
	b := newBuild(t, rewriteFiles("[x](UZH-qotp.pdf) [y](logo.svg) [z](sub/bazo18.html)"))
	b.compile()
	want := `<a href="UZH-qotp.pdf">x</a> <a href="logo.svg">y</a> <a href="sub/bazo18.html">z</a>`
	if got := b.page("events/a.html"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRewritePageAndAnchor(t *testing.T) {
	b := newBuild(t, rewriteFiles("[x](1-sub/1-bazo18.md#top) [y](../2-about.md?a=1)"))
	b.compile()
	want := `<a href="sub/bazo18.html#top">x</a> <a href="../about.html?a=1">y</a>`
	if got := b.page("events/a.html"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRewriteDirectory(t *testing.T) {
	b := newBuild(t, rewriteFiles("[x](../1-events[Events]/) [y](1-sub)"))
	b.compile()
	// goldmark percent-encodes the brackets, which the rewrite reads through
	want := `<a href="index.html">x</a> <a href="sub/index.html">y</a>`
	if got := b.page("events/a.html"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRewriteImage(t *testing.T) {
	b := newBuild(t, rewriteFiles("![pic](2025-UZH-qotp.pdf)"))
	b.compile()
	want := `<img src="UZH-qotp.pdf" alt="pic">`
	if got := b.page("events/a.html"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRewriteLeavesOtherLinksAlone(t *testing.T) {
	content := "[a](https://example.com/2025-x.pdf) [b](mailto:a@b.c) [c](#2025-x) [d](/2025-x.pdf) [e](${root}2025-x.pdf)"
	b := newBuild(t, rewriteFiles(content))
	b.compile()
	got := b.page("events/a.html")
	for _, href := range []string{
		`href="https://example.com/2025-x.pdf"`, `href="mailto:a@b.c"`,
		`href="#2025-x"`, `href="/2025-x.pdf"`, `href="../2025-x.pdf"`,
	} {
		if !strings.Contains(got, href) {
			t.Errorf("%s missing from %q", href, got)
		}
	}
}

func TestRewriteInListing(t *testing.T) {
	// the listing of the directory shows the item's content; it lives in the
	// same directory, so the link reads the same
	b := newBuild(t, rewriteFiles("[x](2025-UZH-qotp.pdf)"))
	b.compile()
	if got := b.read("events/index.html"); !strings.Contains(got, `<a href="UZH-qotp.pdf">x</a>`) {
		t.Errorf("listing = %q", got)
	}
}

func TestRewritePulledIntoOtherDirectory(t *testing.T) {
	files := rewriteFiles("[x](2025-UZH-qotp.pdf)")
	files["3-pull.link"] = "url=events/a\n"
	b := newBuild(t, files)
	b.compile()
	// pulled to the root, the link is relative to the page it ends up on
	if got := b.page("pull.html"); got != `<a href="events/UZH-qotp.pdf">x</a>` {
		t.Errorf("got %q", got)
	}
}

func TestRewriteHTMLFile(t *testing.T) {
	files := rewriteFiles("a")
	files["1-events[Events]/3-b.html"] = `<body><a href="2025-UZH-qotp.pdf">x</a></body>`
	b := newBuild(t, files)
	b.compile()
	if got := b.read("events/b.html"); got != `<a href="UZH-qotp.pdf">x</a>` {
		t.Errorf("got %q", got)
	}
}

func TestRewriteMarkdownCopy(t *testing.T) {
	b := newBuild(t, rewriteFiles("[x](2025-UZH-qotp.pdf)\n\n[r]: 1-sub/1-bazo18.md\n"))
	b.xdocc("markdown: true\n")
	b.compile()
	got := b.read("events/a.md")
	if !strings.Contains(got, "[x](UZH-qotp.pdf)") || !strings.Contains(got, "[r]: sub/bazo18.html") {
		t.Errorf("markdown copy = %q", got)
	}
}

func TestRewriteFollowsTargetAcrossCache(t *testing.T) {
	files := rewriteFiles("[x](2026-UZH-qotp.pdf)")
	b := newBuild(t, files)
	b.compile()
	if got := b.page("events/a.html"); got != `<a href="2026-UZH-qotp.pdf">x</a>` {
		t.Fatalf("a link to nothing is left as written: %q", got)
	}
	// a.md is unchanged and its rendering comes from the cache, but the file
	// it links to now exists: the link has to follow the tree, not the cache
	b.remove("1-events[Events]/2025-UZH-qotp.pdf")
	b.file("1-events[Events]/2026-UZH-qotp.pdf", "pdf")
	hits := b.cache.Hits
	b.compile()
	if b.cache.Hits == hits {
		t.Fatal("a.md was not served from the cache; the test proves nothing")
	}
	if got := b.page("events/a.html"); got != `<a href="UZH-qotp.pdf">x</a>` {
		t.Errorf("got %q", got)
	}
}

func TestRewriteWarnsAboutDeadSourceLinks(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	b := newBuild(t, rewriteFiles("[x](2024-UZH-qotp.pdf) [y](missing.pdf)"))
	b.compile()
	out := logs.String()
	if !strings.Contains(out, `"2024-UZH-qotp.pdf"`) {
		t.Errorf("no warning for the dead source link: %q", out)
	}
	if strings.Contains(out, "missing.pdf") {
		t.Errorf("a link without an order prefix is not second-guessed: %q", out)
	}
	if n := strings.Count(out, "2024-UZH-qotp.pdf"); n != 1 {
		t.Errorf("warned %d times, want once", n)
	}
	if got := b.page("events/a.html"); !strings.Contains(got, `href="2024-UZH-qotp.pdf"`) {
		t.Errorf("a dead link is left as written: %q", got)
	}
}

func TestRelativeURL(t *testing.T) {
	for _, tc := range []struct{ from, to, want string }{
		{"", "a.html", "a.html"},
		{"", "events/a.pdf", "events/a.pdf"},
		{"events/", "events/a.pdf", "a.pdf"},
		{"events/", "about.html", "../about.html"},
		{"a/b/", "a/c/x.html", "../c/x.html"},
		{"a/", "a/b/index.html", "b/index.html"},
	} {
		if got := relativeURL(tc.from, tc.to); got != tc.want {
			t.Errorf("relativeURL(%q, %q) = %q, want %q", tc.from, tc.to, got, tc.want)
		}
	}
}
