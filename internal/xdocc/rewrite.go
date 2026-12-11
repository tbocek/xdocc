package xdocc

import (
	"html"
	"log"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Links in content are written against the source tree, because that is what
// the author sees: [slides](2025-UZH-qotp.pdf) next to the file called
// 2025-UZH-qotp.pdf. That file is published as UZH-qotp.pdf, so such a link is
// rewritten to the published name. A link that already uses the published name
// is left as it is - both spellings point at the same file, and the output has
// only one copy of it.
//
// The rewrite runs on the rendered content, after the cache: a link depends on
// the names of other files, which the cached rendering of this one cannot know
// about when they are renamed.

// htmlLink finds the link attributes goldmark writes, and the ones an author
// writes the same way in an .html file.
var htmlLink = regexp.MustCompile(`(?i)(\s(?:href|src)=)"([^"]*)"`)

// markdownInline finds the destination of an inline link or image,
// [text](dest) and ![alt](dest "title").
var markdownInline = regexp.MustCompile(`(\]\()([^)\s]+)`)

// markdownReference finds the destination of a reference definition,
// [label]: dest.
var markdownReference = regexp.MustCompile(`(?m)^( {0,3}\[[^\]]+\]:[ \t]*)(\S+)`)

// rewriteHTML rewrites the links of an item's rendered HTML for the page in
// pageDir.
func (c *compiler) rewriteHTML(content string, item, pageDir *Item) string {
	return htmlLink.ReplaceAllStringFunc(content, func(match string) string {
		parts := htmlLink.FindStringSubmatch(match)
		href, ok := c.rewriteLink(html.UnescapeString(parts[2]), item, pageDir)
		if !ok {
			return match
		}
		return parts[1] + `"` + html.EscapeString(href) + `"`
	})
}

// rewriteMarkdown does the same for the markdown copy of a page.
func (c *compiler) rewriteMarkdown(content string, item, pageDir *Item) string {
	replace := func(re *regexp.Regexp) func(string) string {
		return func(match string) string {
			parts := re.FindStringSubmatch(match)
			href, ok := c.rewriteLink(parts[2], item, pageDir)
			if !ok {
				return match
			}
			return parts[1] + href
		}
	}
	content = markdownInline.ReplaceAllStringFunc(content, replace(markdownInline))
	return markdownReference.ReplaceAllStringFunc(content, replace(markdownReference))
}

// rewriteLink returns the published form of a link written in item, relative
// to pageDir, and reports whether it differs from the link as written. Links
// it has no business with - absolute URLs, rooted paths, anchors, placeholders
// - are left alone.
func (c *compiler) rewriteLink(link string, item, pageDir *Item) (string, bool) {
	if !isRelativeLink(link) || item.Parent == nil {
		return "", false
	}
	target, suffix := link, ""
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		target, suffix = target[:i], target[i:]
	}
	decoded, err := url.PathUnescape(target)
	if err != nil {
		decoded = target
	}
	found, renamed, ok := resolveSourcePath(item.Parent, decoded)
	if !ok {
		c.warnLink(item, link, decoded)
		return "", false
	}
	if !renamed {
		return "", false
	}
	return relativeURL(pageDir.Dir, found.Link()) + suffix, true
}

// isRelativeLink reports whether a link points into the site relative to the
// file it is written in.
func isRelativeLink(link string) bool {
	switch {
	case link == "",
		strings.HasPrefix(link, "#"),
		strings.HasPrefix(link, "/"),
		strings.HasPrefix(link, "?"),
		strings.Contains(link, "${"):
		return false
	}
	// a scheme ("https:", "mailto:") comes before the first "/"
	if i := strings.IndexByte(link, ':'); i >= 0 && !strings.Contains(link[:i], "/") {
		return false
	}
	return true
}

// resolveSourcePath walks a relative path from dir. Every segment may be the
// name on disk or the published name. It returns the item the path ends at and
// whether any segment used a name on disk that is not also the published one -
// whether the link has to be rewritten at all.
func resolveSourcePath(dir *Item, p string) (*Item, bool, bool) {
	renamed := false
	segments := strings.Split(p, "/")
	current := dir
	for i, segment := range segments {
		last := i == len(segments)-1
		switch segment {
		case "", ".":
			continue
		case "..":
			if current.Parent == nil {
				return nil, false, false
			}
			current = current.Parent
			continue
		}
		if !current.IsDir {
			return nil, false, false
		}
		if last && segment == IndexURL+".html" {
			// the generated page of the directory, which is no child of it
			continue
		}
		child, onDisk := findSourceChild(current, segment)
		if child == nil {
			return nil, false, false
		}
		if onDisk {
			renamed = true
		}
		current = child
	}
	return current, renamed, true
}

// findSourceChild looks for a child of dir by its published name, then by its
// name on disk. The second result says it was found only by the name on disk.
func findSourceChild(dir *Item, segment string) (*Item, bool) {
	for _, child := range dir.Children {
		if publishedName(child) == segment {
			return child, false
		}
	}
	for _, child := range dir.Children {
		if child.FileName == segment {
			return child, true
		}
	}
	return nil, false
}

// publishedName is the last segment of an item's path in the output.
func publishedName(item *Item) string {
	if item.IsDir {
		return path.Base(strings.TrimSuffix(item.Dir, "/"))
	}
	return path.Base(item.URL)
}

// relativeURL is the path from the directory fromDir ("docs/", "" at the root)
// to target, a path from the site root.
func relativeURL(fromDir, target string) string {
	var from []string
	if fromDir != "" {
		from = strings.Split(strings.TrimSuffix(fromDir, "/"), "/")
	}
	to := strings.Split(target, "/")
	i := 0
	for i < len(from) && i < len(to)-1 && from[i] == to[i] {
		i++
	}
	return strings.Repeat("../", len(from)-i) + strings.Join(to[i:], "/")
}

// warnLink reports a link that looks like it was meant for the source tree but
// points at nothing in it, once per item and link. A link without an order
// prefix in it may point at anything the server has beside the site, so it is
// not second-guessed.
func (c *compiler) warnLink(item *Item, link, decoded string) {
	looksLikeSource := false
	for segment := range strings.SplitSeq(decoded, "/") {
		if segment != "." && segment != ".." && ParseName(segment).HasOrder {
			looksLikeSource = true
			break
		}
	}
	if !looksLikeSource {
		return
	}
	key := item.Rel + "\x00" + link
	if c.warned[key] {
		return
	}
	c.warned[key] = true
	log.Printf("xdocc: %s: link %q points at nothing in the source tree", item.Rel, link)
}
