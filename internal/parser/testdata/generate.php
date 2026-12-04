<?php
/**
 * Generate golden .html fixtures from the real DokuWiki PHP parser.
 *
 * Usage (from repo root):
 *   php internal/parser/testdata/generate.php /path/to/dokuwiki-reference
 *
 * Environment is pinned (base URL, page ID, media salt) so goldens are
 * deterministic across runs and installs.
 */
$reference = $argv[1] ?? getenv('DOKU_REFERENCE');
if (!$reference || !is_dir($reference)) {
    fwrite(STDERR, "Usage: php generate.php /path/to/dokuwiki-reference\n");
    exit(1);
}
$reference = rtrim($reference, '/');

// Minimal bootstrap: avoid PHPUnit/_test harness, just init DokuWiki.
error_reporting(E_ALL & ~E_NOTICE & ~E_DEPRECATED);
define('DOKU_INC', $reference . '/');
define('NOSESSION', true);
define('SIMPLE_TEST', true); // deterministic auth_cookiesalt() == 'test'
define('DOKU_BASE', '/wiki/');
define('DOKU_URL', 'https://wiki.example.com/wiki/');
$_SERVER = array_merge([
    'REQUEST_METHOD' => 'GET',
    'SCRIPT_NAME' => '/wiki/doku.php',
    'REQUEST_URI' => '/wiki/doku.php?id=test:page',
    'SERVER_PORT' => '80',
    'HTTP_HOST' => 'wiki.example.com',
    'SERVER_NAME' => 'wiki.example.com',
    'REMOTE_ADDR' => '127.0.0.1',
    'REQUEST_TIME' => time(),
], $_SERVER);
$_GET = [];
$_POST = [];
require_once DOKU_INC . 'vendor/autoload.php';
require_once DOKU_INC . 'inc/init.php';

// Pin the page ID used by links.
$ID = 'test:page';

$dir = __DIR__;
foreach (glob($dir . '/*.txt') as $txt) {
    $html = $txt . '.html';
    $text = file_get_contents($txt);
    $ins = p_get_instructions($text);
    $info = [];
    $out = p_render('xhtml', $ins, $info);
    file_put_contents($html, $out);
    fwrite(STDERR, "generated " . basename($html) . "\n");
}
