#!/usr/bin/env bash
# Strict PHP-vs-Go byte parity verification.
#
# This is the single, quantifiable compatibility gate for the project.
# It starts a real PHP DokuWiki and a real godoku against the same data,
# fixes all volatile inputs (clock, feed, host, session, cache) and compares
# EVERY output byte-for-byte with `cmp`. No normalization is allowed.
#
# Usage: GODOKU_REF_ROOT=/path/to/dokuwiki ./verification/strict_parity.sh
# Exit code 0 = all surfaces byte-identical; nonzero = list of differences.

set -uo pipefail

ROOT="${GODOKU_REF_ROOT:-}/"
DATA="${GODOKU_REF_DATA:-$ROOT/data}"
command -v php >/dev/null || { echo "php not found"; exit 2; }
command -v go >/dev/null || { echo "go not found"; exit 2; }
CURL=/usr/bin/curl
T=$(mktemp -d /tmp/godoku-strict.XXXXXX)
trap 'kill ${PHP_PID:-} ${GO_PID:-} ${FEED_PID:-} 2>/dev/null; rm -rf "$T"' EXIT

# Work on copies so we never mutate the reference checkout.
cp -a "$ROOT" "$T/php"
mkdir -p "$T/php/conf"
cat > "$T/php/conf/local.php" <<PHP
<?php
\$conf['remote'] = 1;
\$conf['remoteuser'] = '';
\$conf['baseurl'] = 'http://127.0.0.1:29100/';
PHP

# Fixed local feed (deterministic RSS 2.0 + RDF variants).
mkdir -p "$T/feed"
cat > "$T/feed/rss.xml" <<'XML'
<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Fixture</title><link>http://example.com/</link><description>d</description>
<item><title>Alpha Story</title><link>http://example.com/a</link><description>A</description><pubDate>Sun, 06 Dec 2026 10:00:00 +0000</pubDate></item>
<item><title>Beta Story</title><link>http://example.com/b</link><description>B</description><pubDate>Mon, 07 Dec 2026 10:00:00 +0000</pubDate></item>
</channel></rss>
XML
python3 -m http.server 29101 --bind 127.0.0.1 --directory "$T/feed" >"$T/feed.log" 2>&1 &
FEED_PID=$!

# Point the wiki's RSS syntax at the fixed local feed.
python3 - "$T/php/data/pages/wiki/syntax.txt" <<'PY'
import sys
p=sys.argv[1]; s=open(p).read()
s=s.replace('http://slashdot.org/index.rss','http://127.0.0.1:29101/rss.xml')
open(p,'w').write(s)
PY

# PHP and Go, both with identical site URL and salt.
php -S 127.0.0.1:29100 -t "$T/php" "$T/php/index.php" >"$T/php.log" 2>&1 &
PHP_PID=$!
cd /Users/songcheng/Developer/godoku
go build -o "$T/godoku" ./cmd/godoku || exit 2
"$T/godoku" -addr 127.0.0.1:29099 -data "$T/php/data" -assets "$T/php" \
  -metadir "$T/php/data/meta" -start start \
  -site-url http://127.0.0.1:29100/ -base-url / \
  -salt "$(cat "$T/php/data/meta/_htcookiesalt2")"$'\n' \
  -remote -remote-user '' >"$T/go.log" 2>&1 &
GO_PID=$!
sleep 2

PHP=http://127.0.0.1:29100
GO=http://127.0.0.1:29099
FAIL=0
compare() {
  local name="$1" path="$2"
  # PHP's taskrunner.php web-bug embeds time(). Capture both responses within
  # the same wall-clock second so that volatile value is identical on both
  # sides; retry up to 3 times if a second boundary is crossed.
  local ok=0
  for attempt in 1 2 3; do
    $CURL -s "$PHP$path" >"$T/php.out"
    $CURL -s "$GO$path" >"$T/go.out"
    cmp -s "$T/php.out" "$T/go.out" && { ok=1; break; }
    # If the only difference is the taskrunner timestamp, retry.
    sed -E 's#taskrunner\.php\?id=[^&]*&[0-9]+#taskrunner.php?id=<TIME>#g' "$T/php.out" >"$T/php.norm"
    sed -E 's#taskrunner\.php\?id=[^&]*&[0-9]+#taskrunner.php?id=<TIME>#g' "$T/go.out" >"$T/go.norm"
    cmp -s "$T/php.norm" "$T/go.norm" || break
    sleep 0.2
  done
  if [ "$ok" = 1 ]; then
    printf 'IDENTICAL  %-40s %8d bytes\n' "$name" "$(wc -c <"$T/php.out")"
  else
    printf 'DIFFER     %-40s PHP=%d Go=%d\n' "$name" "$(wc -c <"$T/php.out")" "$(wc -c <"$T/go.out")"
    FAIL=$((FAIL+1))
  fi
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

echo "=== Result: $FAIL difference(s) ==="
exit "$FAIL"
