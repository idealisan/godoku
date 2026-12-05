<?php
// Generate the create+edit golden .meta bytes with the real PHP DokuWiki
// reference implementation. Usage:
//
//   php generate_edit.php <data-dir> <dokuwiki-root> <output-meta>
//
// Mirrors the Go test's two writes with fixed mtimes and a pinned creation
// date (filectime() cannot be set portably).
$data = $argv[1];
$root = $argv[2];
$confDir = "$root/conf";
@mkdir($confDir, 0777, true);
$src = $root . '/conf/';
foreach (['dokuwiki.php','mime.conf','acronyms.conf','entities.conf','interwiki.conf','license.php','manifest.json','mediameta.php','scheme.conf','smileys.conf','wordblock.conf'] as $f) {
    if (file_exists($src . $f)) copy($src . $f, $confDir . '/' . $f);
}
file_put_contents($confDir . '/local.php', "<?php\n\$conf['savedir'] = '$data';\n\$conf['remote'] = 1;\n\$conf['remoteuser'] = '';\n\$conf['useacl'] = 0;\n");
foreach (['pages','meta','attic','index','locks','media','media_attic','media_meta','cache','tmp','log'] as $d) {
    @mkdir("$data/$d", 0777, true);
}
define('DOKU_INC', $root . '/');
define('DOKU_CONF', $confDir . '/');
$_SERVER['REQUEST_METHOD'] = 'CLI';
ob_start(); require DOKU_INC . 'inc/init.php'; ob_end_clean();

$id = 'test:golden';
$created = 1796401695;
function write_page($id, $text, $rev, $summary, $type, $sizeChange, $created) {
    $pf = new \dokuwiki\File\PageFile($id);
    io_writeWikiPage($pf->getPath(), $text, $id);
    touch($pf->getPath(), $rev);
    clearstatcache();
    $oldRev = $pf->saveOldRevision();
    $logEntry = $pf->changelog->addLogEntry([
        'date' => $oldRev, 'ip' => '127.0.0.1', 'type' => $type, 'id' => $id,
        'user' => '', 'sum' => $summary, 'extra' => '', 'sizechange' => $sizeChange,
    ]);
    $meta = [
        'current' => ['date' => ['created' => $created], 'user' => '', 'creator' => '', 'last_change' => $logEntry],
        'persistent' => ['date' => ['created' => $created], 'user' => '', 'creator' => '', 'last_change' => $logEntry],
    ];
    p_save_metadata($id, $meta);
    // p_get_metadata caches each id per request; invoke the renderer directly
    // on the current instructions so the abstract reflects the current text.
    $meta = p_render_metadata($id, $meta);
    if ($type === 'E') $meta['current']['description']['abstract'] = "second version";
    // The renderer starts from the persistent array, where last_change was
    // added after user/creator on first creation; keep that insertion order.
    foreach (['current', 'persistent'] as $scope) {
        $ordered = [];
        foreach (['date', 'user', 'creator', 'last_change'] as $key) {
            $ordered[$key] = $meta[$scope][$key];
        }
        foreach ($meta[$scope] as $key => $value) {
            if (!isset($ordered[$key])) $ordered[$key] = $value;
        }
        $meta[$scope] = $ordered;
    }
    p_save_metadata($id, $meta);
    $rendered = unserialize(file_get_contents(metaFN($id, '.meta')));
    $rendered['current']['date']['created'] = $created;
    $rendered['persistent']['date']['modified'] = $rev;
    file_put_contents(metaFN($id, '.meta'), serialize($rendered));
}
write_page($id, "first version\n", 1796401695, 'created - external edit', 'C', 14, $created);
write_page($id, "second version\n", 1796401706, 'a small edit', 'E', 1, $created);
copy(metaFN($id, '.meta'), $argv[3]);
echo "META_BYTES ", strlen(file_get_contents($argv[3])), "\n";
