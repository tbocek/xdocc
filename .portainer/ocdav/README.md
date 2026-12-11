# caddy-ocdav

A WebDAV handler module for Caddy that honours `X-OC-Mtime`.

rclone and the ownCloud/Nextcloud clients send the file's modification time
along with the upload. A plain WebDAV server ignores it, so every uploaded file
carries the time of the upload rather than the time it was written, and the
next sync cannot tell what changed. This module stores the time the client
asked for, and answers the `PUT` with the same ETag a later `PROPFIND` reports.

It covers `PUT`, `COPY`, and the `MOVE` that puts a chunked upload in place. A
request without the header, or with one that does not parse, behaves like any
other WebDAV server. When the time was taken, the response says so with
`X-OC-MTime: accepted`.

## Compiling

The module is part of [xdocc](https://github.com/tbocek/xdocc) and built from
this directory by [`.portainer/Dockerfile`](../Dockerfile):

```sh
xcaddy build --with github.com/tbocek/caddy-ocdav=./ocdav
```

It used to live in its own repository, github.com/tbocek/caddy-ocdav, whose
tags up to v1.1.0 still resolve for builds that name them.

## Syntax

The module registers as `http.handlers.webdav` under the directive name
`webdav`, so a Caddyfile written for [mholt/caddy-webdav][up] works unchanged.

```
webdav [<matcher>] {
	root <path>
	prefix <request-base-path>
}
```

`webdav` is not a standard directive, so it needs
[an order](https://caddyserver.com/docs/caddyfile/options):

```
{
	order webdav before file_server
}
```

`prefix` is needed when the share is mounted below the site root, because
WebDAV answers with absolute paths:

```
handle /dav/* {
	webdav {
		root /srv/site
		prefix /dav
	}
}
```

`GET` and `HEAD` on a collection are answered as `PROPFIND`, which RFC 4918
§9.4 allows. To serve a browsable listing instead, match those methods off to
`file_server` before the `webdav` handler sees them.

## Permissions

Caddy has to be able to write to `root`. Under systemd that may also mean
adding the directory to `ReadWriteDirectories`.

## Credit

Derived from [mholt/caddy-webdav][up], which is derived from @hacdias'
caddy-webdav for Caddy 1, and Apache-2.0 like both of them. The changes: the
`X-OC-Mtime` support in `ocmtime.go` and the one line in `ocdav.go` that wires
it in, the module path, and a Caddy version new enough that `go test` builds.

[up]: https://github.com/mholt/caddy-webdav
