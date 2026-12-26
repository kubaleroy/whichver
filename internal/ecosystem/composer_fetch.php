<?php
// Resolves and downloads Composer packages. Runs with network access in the
// Composer image, with scripts and plugins off, so it runs no package code.
//
// Composer cannot resolve as of a date, but Packagist's metadata has the date
// of every version. So Composer talks to a small repository, this same file
// under PHP's built-in web server, that shows only what existed back then.
error_reporting(E_ALL);
ini_set('display_errors', 'stderr');
$req = json_decode(file_get_contents('/work/build/request.json'), true, 32, JSON_THROW_ON_ERROR);

if (PHP_SAPI === 'cli-server') {
    header('Content-Type: application/json');
    if (!preg_match('{^/(dated|any)/(packages\.json|p2/([a-z0-9_.-]+/[a-z0-9_.-]+)\.json)$}', $_SERVER['REQUEST_URI'], $m) || str_contains($m[2], '..')) {
        http_response_code(404); // among them all development branches
        exit('{}');
    }
    if (!isset($m[3])) {
        exit(json_encode(['packages' => [], 'metadata-url' => "/$m[1]/p2/%package%.json"]));
    }
    $list = versions($m[3]);
    if ($list === null) {
        http_response_code(404);
        exit('{}');
    }
    $out = [];
    foreach ($list as $v) {
        $tested = $m[3] === $req['name'];
        if ($tested ? $v['version'] !== $req['version'] : $m[1] === 'dated' && $req['before'] !== '' && strtotime($v['time'] ?? '') > strtotime($req['before'])) {
            continue;
        }
        $url = $v['dist']['url'] ?? '';
        if (!is_string($url) || !str_starts_with($url, 'https://') || !in_array($v['dist']['type'] ?? '', ['zip', 'tar', 'gzip', 'xz', 'rar'], true)) {
            continue;
        }
        // GitHub's API answers 60 requests an hour; this is where it redirects to.
        $v['dist']['url'] = preg_replace('{^https://api\.github\.com/repos/([\w.-]+/[\w.-]+)/zipball/([\w.-]+)$}', 'https://codeload.github.com/$1/legacy.zip/$2', $url);
        unset($v['source'], $v['require-dev'], $v['abandoned'], $v['notification-url']);
        $out[] = $v;
    }
    exit(json_encode(['packages' => [$m[3] => $out]]));
}

// versions returns a package's metadata, or null if there is no such package.
function versions(string $name): ?array
{
    $path = "/cache/p2/$name.json";
    if (!is_file($path) || time() - filemtime($path) > 3600) {
        for ($try = 1; ; $try++) {
            $c = curl_init("https://repo.packagist.org/p2/$name.json");
            curl_setopt_array($c, [CURLOPT_RETURNTRANSFER => true, CURLOPT_TIMEOUT => 60, CURLOPT_USERAGENT => 'whichver', CURLOPT_ENCODING => '']);
            if (getenv('SSL_CERT_FILE')) {
                curl_setopt($c, CURLOPT_CAINFO, getenv('SSL_CERT_FILE'));
            }
            $body = curl_exec($c);
            $code = curl_getinfo($c, CURLINFO_RESPONSE_CODE);
            if ($code === 200 || $code === 404) {
                break;
            }
            if ($try === 3) {
                http_response_code(502);
                exit("packagist answered $code " . curl_error($c));
            }
            sleep($try);
        }
        @mkdir(dirname($path), 0777, true);
        $tmp = $path . '.' . bin2hex(random_bytes(8));
        file_put_contents($tmp, $code === 200 ? $body : '{}');
        rename($tmp, $path);
    }
    $data = json_decode(file_get_contents($path), true);
    if (!isset($data['packages'][$name])) {
        return null;
    }
    // Each entry holds only what differs from the one before.
    $out = [];
    $now = [];
    foreach ($data['packages'][$name] as $v) {
        $now = ($data['minified'] ?? '') !== '' ? array_merge($now, $v) : $v;
        $now = array_filter($now, fn ($x) => $x !== '__unset');
        $out[] = $now;
    }
    return $out;
}

for ($try = 0; ; $try++) {
    $s = stream_socket_server('tcp://127.0.0.1:0');
    $addr = stream_socket_get_name($s, false);
    fclose($s);
    $log = ['file', '/tmp/server.log', 'w'];
    $server = proc_open(['/usr/local/bin/php', '-S', $addr, __FILE__], [['file', '/dev/null', 'r'], $log, $log], $pipes, '/tmp', ['PHP_CLI_SERVER_WORKERS' => '6'] + getenv());
    for ($i = 0; $i < 100; $i++) {
        usleep(50000);
        if (!proc_get_status($server)['running']) {
            break;
        }
        if (@file_get_contents("http://$addr/any/packages.json")) {
            break 2;
        }
    }
    if ($try === 3) {
        fwrite(STDERR, "error: cannot start the local repository\n");
        exit(1);
    }
}
register_shutdown_function(fn () => proc_terminate($server));

$env = getenv();
unset($env['http_proxy'], $env['HTTP_PROXY'], $env['CGI_HTTP_PROXY']);
$env['NO_PROXY'] = $env['no_proxy'] = ltrim(($env['NO_PROXY'] ?? '') . ',127.0.0.1', ',');
$env['COMPOSER_HOME'] = '/tmp/composer';
$env['COMPOSER_NO_SECURITY_BLOCKING'] = '1';

$first = null;
foreach ([['dated', false], ['dated', true], ['any', false], ['any', true]] as [$mode, $anyPHP]) {
    if ($mode === 'any' && $req['before'] === '') {
        break;
    }
    file_put_contents('/work/composer.json', json_encode([
        'require' => [$req['name'] => '*'] + $req['with'],
        'repositories' => [['type' => 'composer', 'url' => "http://$addr/$mode"], ['packagist.org' => false]],
        'minimum-stability' => 'dev', 'prefer-stable' => true,
        'config' => [
            'platform' => ['php' => $req['php']], 'platform-check' => false, 'secure-http' => false,
            'allow-plugins' => false, 'audit' => ['block-insecure' => false],
            'cache-files-dir' => '/cache/composer', 'cache-repo-dir' => '/tmp/repo',
        ],
    ], JSON_UNESCAPED_SLASHES));
    $args = ['/usr/local/bin/php', '-d', 'memory_limit=1500M', '/usr/bin/composer', 'update', '--no-scripts', '--no-plugins', '--no-interaction',
        '--no-progress', '--no-audit', '--no-ansi', '--prefer-dist', '--ignore-platform-req=ext-*', '--ignore-platform-req=lib-*'];
    if ($anyPHP) {
        $args[] = '--ignore-platform-req=php';
    }
    $p = proc_open($args, [['file', '/dev/null', 'r'], ['file', '/tmp/out', 'w'], ['file', '/tmp/err', 'w']], $pipes, '/work', $env);
    $code = proc_close($p);
    $err = file_get_contents('/tmp/err');
    if ($code === 0) {
        if ($mode === 'any') {
            fwrite(STDERR, "note: dependencies are not limited to the release date\n");
        }
        exit(0);
    }
    if ($code !== 2) { // not a problem of the set of versions
        fwrite(STDERR, $err);
        exit(1);
    }
    $first ??= $err;
}
fwrite(STDERR, $first);
if (preg_match('{^\s+- (.+)$}m', $first, $m)) {
    fwrite(STDERR, "error: $m[1]\n");
}
exit(1);
