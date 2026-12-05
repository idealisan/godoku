#!/usr/bin/env bash
# Strict PHP-vs-Go byte parity verification.
#
# This is the single, quantifiable compatibility gate for the project.
# It starts a real PHP DokuWiki and a real godoku against the same data,
# fixes all volatile inputs (clock, feed, host, session, cache) and compares
# EVERY output byte-for-byte with `cmp`. No normalization of response bodies
# is allowed.
#
# Usage:
#   GODOKU_REF_ROOT=/path/to/dokuwiki \
#   GODOKU_REF_DATA=/path/to/dokuwiki/data \
#       ./verification/strict_parity.sh
#
# Optional:
#   GODOKU_REF_COMMIT=<sha>  verify/check out that PHP commit in the temp copy
#   GODOKU_FEED_PORT=<port>  local deterministic RSS feed port (default 29102)
#
# Exit code 0 = all surfaces byte-identical; nonzero = list of differences.

set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname -- "$SCRIPT_DIR")"

: "${GODOKU_REF_ROOT:?GODOKU_REF_ROOT must point at the PHP DokuWiki checkout}"
: "${GODOKU_REF_DATA:?GODOKU_REF_DATA must point at the reference data directory}"
ROOT="$(cd -- "$GODOKU_REF_ROOT" && pwd)"
DATA="$(cd -- "$GODOKU_REF_DATA" && pwd)"
PIN="${GODOKU_REF_COMMIT:-}"
FEED_PORT="${GODOKU_FEED_PORT:-29102}"

command -v php >/dev/null || { echo "php not found"; exit 2; }
command -v go >/dev/null || { echo "go not found"; exit 2; }
command -v python3 >/dev/null || { echo "python3 not found"; exit 2; }
CURL=/usr/bin/curl
[ -x "$CURL" ] || { echo "$CURL not found"; exit 2; }
# Loopback requests must never go through a developer HTTP proxy.
CURL_ARGS=(--noproxy '*' -sS --max-time 15)

T=$(mktemp -d /tmp/godoku-strict.XXXXXX)
trap 'kill ${PHP_PID:-} ${GO_PID:-} ${FEED_PID:-} 2>/dev/null || true; rm -rf "$T"' EXIT

# Work on copies so we never mutate the reference checkout.
cp -a "$ROOT" "$T/php"
if [ -n "$PIN" ]; then
  command -v git >/dev/null || { echo "git not found (needed for GODOKU_REF_COMMIT)"; exit 2; }
  git -C "$ROOT" rev-parse --verify "${PIN}^{commit}" >/dev/null
  git -C "$T/php" checkout -q --detach "$PIN"
fi
# GODOKU_REF_DATA is authoritative: both servers must see the same data tree.
rm -rf "$T/php/data"
cp -a "$DATA" "$T/php/data"
mkdir -p "$T/php/conf"
cat > "$T/php/conf/local.php" <<PHP
<?php
\$conf['remote'] = 1;
\$conf['remoteuser'] = '';
\$conf['baseurl'] = 'http://127.0.0.1:29100/';
PHP

SALT_FILE="$T/php/data/meta/_htcookiesalt2"
[ -s "$SALT_FILE" ] || { echo "missing $SALT_FILE"; exit 2; }

# Fixed local feed (deterministic RSS 2.0 + RDF variants).
mkdir -p "$T/feed"
cat > "$T/feed/rss.xml" <<'XML'
<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Fixture</title><link>http://example.com/</link><description>d</description>
<item><title>Alpha Story</title><link>http://example.com/a</link><description>A</description><pubDate>Sun, 06 Dec 2026 10:00:00 +0000</pubDate></item>
<item><title>Beta Story</title><link>http://example.com/b</link><description>B</description><pubDate>Mon, 07 Dec 2026 10:00:00 +0000</pubDate></item>
</channel></rss>
XML
python3 -m http.server "$FEED_PORT" --bind 127.0.0.1 --directory "$T/feed" >"$T/feed.log" 2>&1 &
FEED_PID=$!

# Point the wiki's RSS syntax at the fixed local feed.
python3 - "$T/php/data/pages/wiki/syntax.txt" "$FEED_PORT" <<'PY'
import sys
p, port = sys.argv[1], sys.argv[2]
s = open(p).read()
s = s.replace('http://slashdot.org/index.rss', 'http://127.0.0.1:%s/rss.xml' % port)
open(p, 'w').write(s)
PY

# PHP and Go, both with identical site URL and salt.
php -S 127.0.0.1:29100 -t "$T/php" "$T/php/index.php" >"$T/php.log" 2>&1 &
PHP_PID=$!
go build -o "$T/godoku" "$PROJECT_ROOT/cmd/godoku"
"$T/godoku" -addr 127.0.0.1:29099 -data "$T/php/data" -assets "$T/php" \
  -metadir "$T/php/data/meta" -start start \
  -site-url http://127.0.0.1:29100/ -base-url / \
  -salt "$(cat "$SALT_FILE")" \
  -remote -remote-user '' >"$T/go.log" 2>&1 &
GO_PID=$!

PHP=http://127.0.0.1:29100
GO=http://127.0.0.1:29099

wait_ready() {
  local url="$1" name="$2" i
  for i in $(seq 1 50); do
    if "$CURL" --noproxy '*' -fsS --max-time 2 "$url" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.1
  done
  echo "$name did not become ready: $url"
  return 1
}
wait_ready "$PHP/doku.php?id=start" PHP
wait_ready "$GO/doku.php?id=start" Go

FAIL=0
# compare_curl takes curl arguments containing the literal @URL@ placeholder,
# which is expanded to the PHP and Go base URLs respectively.
compare_curl() {
  local name="$1"; shift
  local -a php_args=() go_args=() arg
  for arg in "$@"; do
    php_args+=("${arg//@URL@/$PHP}")
    go_args+=("${arg//@URL@/$GO}")
  done
  # PHP's taskrunner.php web-bug embeds time(). Capture both responses within
  # the same wall-clock second so that volatile value is identical on both
  # sides; retry up to 3 times if a second boundary is crossed.
  local ok=0
  for attempt in 1 2 3; do
    "$CURL" "${CURL_ARGS[@]}" "${php_args[@]}" >"$T/php.out"
    "$CURL" "${CURL_ARGS[@]}" "${go_args[@]}" >"$T/go.out"
    if cmp -s "$T/php.out" "$T/go.out"; then ok=1; break; fi
    # If the only difference is the taskrunner timestamp, retry.
    sed -E 's#taskrunner\.php\?id=[^&]*&(amp;)?[0-9]+#taskrunner.php?id=<TIME>#g' "$T/php.out" >"$T/php.norm"
    sed -E 's#taskrunner\.php\?id=[^&]*&(amp;)?[0-9]+#taskrunner.php?id=<TIME>#g' "$T/go.out" >"$T/go.norm"
    if ! cmp -s "$T/php.norm" "$T/go.norm"; then break; fi
    sleep 0.2
  done
  if [ "$ok" = 1 ]; then
    printf 'IDENTICAL  %-40s %8d bytes\n' "$name" "$(wc -c <"$T/php.out")"
  else
    printf 'DIFFER     %-40s PHP=%d Go=%d\n' "$name" "$(wc -c <"$T/php.out")" "$(wc -c <"$T/go.out")"
    FAIL=$((FAIL+1))
  fi
}

compare() {
  local name="$1" path="$2"; shift 2
  compare_curl "$name" "@URL@$path" "$@"
}

echo "=== Pages ==="
for id in wiki:welcome wiki:dokuwiki no:such:page start wiki:syntax; do
  compare "page:$id" "/doku.php?id=$id"
done
echo "=== Actions ==="
for act in source edit recent index backlink search diff export_xhtml export_xhtmlbody; do
  compare "action:$act" "/doku.php?id=wiki:welcome&do=$act&q=wiki"
done
echo "=== Generated resources ==="
for p in "/lib/exe/css.php?t=dokuwiki" "/lib/exe/js.php?t=dokuwiki" "/lib/exe/jquery.php" \
         "/lib/exe/manifest.php" "/lib/exe/opensearch.php" "/lib/exe/taskrunner.php" \
         "/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" \
         "/lib/exe/detail.php?id=wiki:welcome&media=wiki:dokuwiki-128.png" "/feed.php"; do
  compare "resource:$p" "$p"
done
echo "=== Remote API ==="
compare_curl "rpc:xmlrpc" -X POST -H 'Content-Type: text/xml' \
  --data-raw '<?xml version="1.0"?><methodCall><methodName>wiki.getRPCVersionSupported</methodName><params></params></methodCall>' \
  @URL@/lib/exe/xmlrpc.php
compare_curl "rpc:jsonrpc-v2" -X POST -H 'Content-Type: application/json' \
  --data-raw '{"jsonrpc":"2.0","method":"core.getWikiTitle","id":1}' \
  @URL@/lib/exe/jsonrpc.php
compare_curl "rpc:jsonrpc-path-info" -X POST -H 'Content-Type: application/json' \
  --data-raw '{}' @URL@/lib/exe/jsonrpc.php/core.getWikiTitle
echo "=== Login and installer ==="
compare "login:form" "/doku.php?id=start&do=login"
compare "install:wizard" "/install.php"

echo "=== Result: $FAIL difference(s) ==="
exit "$FAIL"
