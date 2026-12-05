<?php
// Generate the first-create .meta and attic goldens with the real PHP
// DokuWiki reference implementation. Usage:
//
//   php generate.php <data-dir> <dokuwiki-root> <output-meta> <output-attic>
//
// The data directory must be writable and empty; the script creates the
// standard DokuWiki subdirectories itself.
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
$text = "line1\nline2\n";
$rev = 1796401695;
$summary = 'created - external edit';
$created = 1796400000; // filectime() cannot be set portably; pin it.

$pagefile = wikiFN($id);
io_writeWikiPage($pagefile, $text, $id);
touch($pagefile, $rev);
clearstatcache();

$pf = new \dokuwiki\File\PageFile($id);
$atticRev = $pf->saveOldRevision();
$logEntry = $pf->changelog->addLogEntry([
    'date' => $atticRev, 'ip' => '127.0.0.1', 'type' => 'C', 'id' => $id,
    'user' => '', 'sum' => $summary, 'extra' => '', 'sizechange' => strlen($text),
]);

// updateMetadata() writes date.created and last_change; the renderer then
// adds date.modified and the rendered fields. Reproduce that two-phase write
// with the pinned creation date, letting PHP serialize the final array.
$meta = [
    'current' => ['date' => ['created' => $created], 'user' => '', 'creator' => '', 'last_change' => $logEntry],
    'persistent' => ['date' => ['created' => $created], 'user' => '', 'creator' => '', 'last_change' => $logEntry],
];
p_save_metadata($id, $meta);
p_get_metadata($id, '', true);
$rendered = unserialize(file_get_contents(metaFN($id, '.meta')));
$rendered['current']['date']['created'] = $created;
$rendered['persistent']['date']['created'] = $created;
file_put_contents($argv[3], serialize($rendered));
copy($pf->getPath($atticRev), $argv[4]);
echo "ATticRev ", $atticRev, "\n";
echo "META_BYTES ", strlen(file_get_contents($argv[3])), "\n";
